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
	"image/png"
	"io"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
)

// ── PHOTOGRAPHING AN ANDROID PHONE ───────────────────────────────────────────────────────────────────────────────────

const (
	pictureBytes  = 64 << 20 // the largest picture of a screen that is read
	picturePixels = 40_000_000
)

// photograph is the screen as the phone draws it now, and its sum, as the phone itself would sum it up (askPicture). The pixels cross the
// cable squeezed, in two thirds of the time they take as they are. A phone takes a second to make a PNG of them, which is asked for only
// when they cannot be read.
func (p *droid) photograph(ctx context.Context, skip int) (image.Image, string, error) {
	return photographed(ctx, p.on.Ask, p.serial, skip)
}

// camera is photograph, for a look that is to have the picture too.
func (p *droid) camera() camera {
	ask, serial := p.on.Ask, p.serial
	return func(ctx context.Context, skip int) (image.Image, string, error) {
		return photographed(ctx, ask, serial, skip)
	}
}

func photographed(ctx context.Context, ask android.Asker, serial string, skip int) (image.Image, string, error) {
	get := func(line string) (raw []byte, err error) {
		ctx, stop := context.WithTimeout(ctx, AnswerWithin)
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
