package unofficial

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"

	"github.com/Adrixan/multiposter/gocore/social"
)

// Instagram refuses feed photos narrower than 3:4 or wider than 1.91:1.
// frame leaves photos within these limits untouched. It puts others on white bars, so nothing of the photo is
// lost. Only a rounding difference of up to 1 % is cut off, because it would leave a hairline.
func frame(photo []byte, w, h int) ([]byte, int, int, error) {
	const widest = 191
	canvasW, canvasH := w, h
	switch {
	case w*4 < h*3:
		canvasW = (h*3 + 3) / 4
		if (canvasW-w)*100 <= canvasW {
			canvasW, canvasH = w, w*4/3
		}
	case w*100 > h*widest:
		canvasH = (w*100 + widest - 1) / widest
		if (canvasH-h)*100 <= canvasH {
			canvasW, canvasH = h*widest/100, h
		}
	default:
		return photo, w, h, nil
	}
	source, err := jpeg.Decode(bytes.NewReader(photo))
	if err != nil || canvasW < 1 || canvasH < 1 {
		return nil, 0, 0, social.ImageRejected
	}
	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	corner := image.Pt((canvasW-w)/2, (canvasH-h)/2)
	draw.Draw(canvas, image.Rectangle{Min: corner, Max: corner.Add(image.Pt(w, h))}, source, source.Bounds().Min, draw.Src)
	var out bytes.Buffer
	if jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 92}) != nil {
		return nil, 0, 0, social.ImageRejected
	}
	return out.Bytes(), canvasW, canvasH, nil
}
