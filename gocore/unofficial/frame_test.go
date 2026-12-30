package unofficial

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"
)

func TestFrameKeepsTheWholePhotoWithinInstagramsLimits(t *testing.T) {
	for _, tc := range []struct{ w, h, wantW, wantH int }{
		{1920, 2560, 1920, 2560}, {2560, 1920, 2560, 1920}, {600, 600, 600, 600},
		{1440, 2560, 1920, 2560}, {1919, 2560, 1919, 2558}, {2560, 800, 2560, 1341}, {1911, 1000, 1910, 1000},
	} {
		source := image.NewRGBA(image.Rect(0, 0, tc.w, tc.h))
		draw.Draw(source, source.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
		var b bytes.Buffer
		if jpeg.Encode(&b, source, nil) != nil {
			t.Fatal("fixture")
		}
		out, w, h, err := frame(b.Bytes(), tc.w, tc.h)
		if err != nil || w != tc.wantW || h != tc.wantH || float64(w)/float64(h) < 0.75 || float64(w)/float64(h) > 1.91 {
			t.Fatalf("%dx%d became %dx%d %v", tc.w, tc.h, w, h, err)
		}
		if w == tc.w && h == tc.h {
			if !bytes.Equal(out, b.Bytes()) {
				t.Fatal("changed a photo that fits")
			}
			continue
		}
		got, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil || got.Bounds().Dx() != w || got.Bounds().Dy() != h {
			t.Fatal("size")
		}
		center, _, _, _ := got.At(w/2, h/2).RGBA()
		corner, _, _, _ := got.At(0, 0).RGBA()
		if center > 0x1000 || (w > tc.w || h > tc.h) != (corner > 0xf000) {
			t.Fatal("bars")
		}
	}
	if _, _, _, err := frame([]byte("no photo"), 1, 9); err == nil {
		t.Fatal("damaged photo")
	}
}
