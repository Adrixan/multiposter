package bluesky

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"os"

	"github.com/Adrixan/multiposter/gocore/social"
)

const imageLimit = 2_000_000

type photo struct {
	data          []byte
	width, height int
}

func prepare(ctx context.Context, path string) (photo, error) {
	f, err := os.Open(path)
	if err != nil {
		return photo{}, social.ImageRejected
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, imageLimit+1))
	if err != nil {
		return photo{}, social.ImageRejected
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return photo{}, social.ImageRejected
	}
	// The app supplies an already stripped JPEG. Only decode pixels if it needs shrinking.
	if len(data) <= imageLimit {
		return photo{data, cfg.Width, cfg.Height}, nil
	}
	if int64(cfg.Width)*int64(cfg.Height) > 64_000_000 {
		return photo{}, social.ImageRejected
	}
	img, err := jpeg.Decode(io.MultiReader(bytes.NewReader(data), f))
	if err != nil {
		return photo{}, social.ImageRejected
	}
	var buf bytes.Buffer
	for {
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		for _, q := range []int{90, 75, 60, 45} {
			if ctx.Err() != nil {
				return photo{}, social.Timeout
			}
			buf.Reset()
			if jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}) != nil {
				return photo{}, social.ImageRejected
			}
			if buf.Len() <= imageLimit {
				return photo{buf.Bytes(), w, h}, nil
			}
		}
		// Average each 2x2 block, keeping the memory cost below the original decode.
		dst := image.NewRGBA(image.Rect(0, 0, max(1, w/2), max(1, h/2)))
		for y := 0; y < dst.Rect.Dy(); y++ {
			if ctx.Err() != nil {
				return photo{}, social.Timeout
			}
			for x := 0; x < dst.Rect.Dx(); x++ {
				var r, g, b uint32
				for dy := 0; dy < 2; dy++ {
					for dx := 0; dx < 2; dx++ {
						rr, gg, bb, _ := img.At(min(w-1, 2*x+dx), min(h-1, 2*y+dy)).RGBA()
						r += rr
						g += gg
						b += bb
					}
				}
				i := dst.PixOffset(x, y)
				dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = byte(r>>10), byte(g>>10), byte(b>>10), 255
			}
		}
		img = dst
	}
}
