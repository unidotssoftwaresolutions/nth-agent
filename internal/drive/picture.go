package drive

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

// ── THE PICTURE OF THE SCREEN ────────────────────────────────────────────────────────────────────────────────────────
//
// Scaled so its longer side is screen.PictureLong, as a JPEG, with what must not leave the phone painted over before it is
// scaled: every password field, and everything that shows a value typed as secret.

const (
	pictureBytes  = 64 << 20 // the largest picture of a screen that is read
	picturePixels = 40_000_000
	quality       = 75
	margin        = 6 // painted around a field, in the phone's pixels
)

var errPicture = errors.New("the phone gave no picture of its screen")

// photograph is the screen as the phone draws it now, and its sum, as the phone itself would sum it up (askPicture). The pixels cross the
// cable squeezed, in two thirds of the time they take as they are. A phone takes a second to make a PNG of them, which is asked for only
// when they cannot be read.
func (d *Desk) photograph(ctx context.Context, p *phone, skip int) (image.Image, string, error) {
	return photographed(ctx, d.Ask, p.ID, skip)
}

// cameraOn is photograph, for a look that is to have the picture too.
func (d *Desk) cameraOn(p *phone) camera {
	ask, serial := d.Ask, p.ID
	return func(ctx context.Context, skip int) (image.Image, string, error) {
		return photographed(ctx, ask, serial, skip)
	}
}

func photographed(ctx context.Context, ask android.Asker, serial string, skip int) (image.Image, string, error) {
	get := func(line string) (raw []byte, err error) {
		ctx, stop := context.WithTimeout(ctx, answerWithin)
		defer stop()
		_, err = timed(ctx, "photo", func() (string, error) {
			raw, err = ask(ctx, android.Question{Args: []string{"-s", serial, "exec-out", line}, Max: pictureBytes})
			return "", err
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return raw, err
	}
	if raw, err := get("screencap 2>/dev/null | gzip -1 2>/dev/null"); errors.Is(err, context.DeadlineExceeded) {
		return nil, "", err
	} else if err == nil {
		if img, sum := pixels(unsqueezed(raw), skip); img != nil {
			return img, sum, nil
		}
	}
	raw, err := get("screencap -p")
	if err != nil {
		return nil, "", err
	}
	size, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || size.Width < 1 || size.Height < 1 || size.Width*size.Height > picturePixels {
		return nil, "", errPicture
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", errPicture
	}
	return img, "", nil
}

// unsqueezed is what gzip squeezed, nil when that is not what raw is or it holds more than a picture may.
func unsqueezed(raw []byte) []byte {
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	out, err := io.ReadAll(io.LimitReader(z, pictureBytes+1))
	if err != nil || len(out) > pictureBytes {
		return nil
	}
	return out
}

// pixels reads what screencap writes when it is asked for no format: width, height, pixel format and colours, four bytes each, then the
// pixels. Android 8 and older leave the colours out. nil for anything else.
func pixels(raw []byte, skip int) (image.Image, string) {
	if len(raw) < 16 {
		return nil, ""
	}
	var head [4]int
	for i := range head {
		head[i] = int(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	w, h := head[0], head[1]
	if w < 1 || h < 1 || w > picturePixels || h > picturePixels/w || (head[2] != 1 && head[2] != 2) {
		return nil, ""
	}
	first := len(raw) - w*h*4
	if first != 16 && first != 12 {
		return nil, ""
	}
	sum := ""
	if skip >= 0 && 16+skip <= len(raw) {
		sum = fmt.Sprintf("%d %d %d %d %d %x", skip, w, h, head[2], head[3], md5.Sum(raw[16+skip:])) // a number to know a picture by, not a seal
	}
	img := &image.RGBA{Pix: raw[first:], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 0xff
	}
	return img, sum
}

// private is the places on a tree a picture must not show.
func (d *Desk) private(t *screen.Tree) []screen.Box {
	var boxes []screen.Box
	if t == nil {
		return nil
	}
	for _, n := range t.Nodes {
		if n.Password || (n.Text != "" && d.mask(n.Text) != n.Text) || (n.Desc != "" && d.mask(n.Desc) != n.Desc) {
			boxes = append(boxes, n.Box)
		}
	}
	return boxes
}

// paint covers each box of img. The boxes are in the pixels of a screen that size, which the picture has too unless the phone
// draws it at another one.
func paint(img image.Image, boxes []screen.Box, s screen.Scale) image.Image {
	if len(boxes) == 0 {
		return img
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	fx, fy := 1.0, 1.0
	if s.Width > 0 && s.Height > 0 {
		fx, fy = float64(b.Dx())/float64(s.Width), float64(b.Dy())/float64(s.Height)
	}
	for _, box := range boxes {
		r := image.Rect(int(float64(box.X1-margin)*fx), int(float64(box.Y1-margin)*fy), int(float64(box.X2+margin)*fx)+1, int(float64(box.Y2+margin)*fy)+1)
		draw.Draw(out, r.Intersect(out.Bounds()), image.NewUniform(color.RGBA{0x55, 0x55, 0x55, 0xff}), image.Point{}, draw.Src)
	}
	return out
}

// shrink is img at width by height, each pixel the mean of the ones it stands for, so thin letters stay readable.
func shrink(img image.Image, width, height int) image.Image {
	b := img.Bounds()
	if b.Dx() <= width && b.Dy() <= height {
		return img
	}
	src := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		y1, y2 := y*b.Dy()/height, max((y+1)*b.Dy()/height, y*b.Dy()/height+1)
		for x := range width {
			x1, x2 := x*b.Dx()/width, max((x+1)*b.Dx()/width, x*b.Dx()/width+1)
			var sum [3]int
			for sy := y1; sy < y2; sy++ {
				row := src.Pix[sy*src.Stride+x1*4 : sy*src.Stride+x2*4]
				for i := 0; i+3 < len(row); i += 4 {
					sum[0] += int(row[i])
					sum[1] += int(row[i+1])
					sum[2] += int(row[i+2])
				}
			}
			n := (y2 - y1) * (x2 - x1)
			at := y*out.Stride + x*4
			out.Pix[at], out.Pix[at+1], out.Pix[at+2], out.Pix[at+3] = byte(sum[0]/n), byte(sum[1]/n), byte(sum[2]/n), 0xff
		}
	}
	return out
}

func asJPEG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality})
	return b.Bytes(), err
}
