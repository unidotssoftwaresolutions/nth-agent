package drive

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

// ── THE PICTURE OF THE SCREEN ────────────────────────────────────────────────────────────────────────────────────────
//
// Scaled so its longer side is screen.PictureLong, as a JPEG, with what must not leave the phone painted over before it is
// scaled: every password field, and everything that shows a value typed as secret.

const (
	pictureBytes  = 32 << 20 // the largest PNG of a screen that is read
	picturePixels = 40_000_000
	quality       = 75
	margin        = 6 // painted around a field, in the phone's pixels
)

var errPicture = errors.New("the phone gave no picture of its screen")

// photograph is the screen as the phone draws it now.
func (d *Desk) photograph(ctx context.Context, p *phone) (image.Image, error) {
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	raw, err := d.Ask(ctx, android.Question{Args: []string{"-s", p.ID, "exec-out", "screencap -p"}, Max: pictureBytes})
	if err != nil {
		return nil, err
	}
	size, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || size.Width < 1 || size.Height < 1 || size.Width*size.Height > picturePixels {
		return nil, errPicture
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errPicture
	}
	return img, nil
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
