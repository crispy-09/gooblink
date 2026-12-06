package slim

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"testing"
)

// A screenshot-like picture: flat areas with text-like noise, encoded the way a fast encoder would.
func picture(t *testing.T, alpha bool) []byte { return pictureN(t, alpha, false) }

// pictureN with noise is photo-like: a JPEG is far smaller.
func pictureN(t *testing.T, alpha, noise bool) []byte {
	rng := rand.New(rand.NewPCG(1, 2))
	img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 800; x++ {
			c := color.NRGBA{240, 240, 240, 255}
			if (x/7+y/11)%5 == 0 {
				c = color.NRGBA{uint8(x), uint8(y), 80, 255}
			}
			if noise {
				v := uint8(x/3+y/2) + uint8(rng.IntN(24)) // a gradient with sensor-like grain
				c = color.NRGBA{v, v / 2, 255 - v, 255}
			}
			if alpha && x < 40 {
				c.A = 128
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	(&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img)
	return b.Bytes()
}

func TestLosslessKeepsEveryPixel(t *testing.T) {
	in := picture(t, false)
	out, ext, err := PNG(in, Lossless)
	if err != nil || ext != ".png" || len(out) >= len(in) {
		t.Fatalf("%v %s %d → %d", err, ext, len(in), len(out))
	}
	a, _ := png.Decode(bytes.NewReader(in))
	b, _ := png.Decode(bytes.NewReader(out))
	for y := 0; y < 500; y++ {
		for x := 0; x < 800; x++ {
			if color.NRGBAModel.Convert(a.At(x, y)) != color.NRGBAModel.Convert(b.At(x, y)) {
				t.Fatalf("pixel %d,%d changed", x, y)
			}
		}
	}
	t.Logf("lossless: %d → %d bytes", len(in), len(out))
}

func TestLossyIsAJPEGUnlessTransparent(t *testing.T) {
	in := pictureN(t, false, true)
	out, ext, err := PNG(in, Lossy)
	if err != nil || ext != ".jpg" {
		t.Fatalf("%v %s", err, ext)
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatal(err)
	}
	t.Logf("lossy: %d → %d bytes", len(in), len(out))
	clear, _, _ := PNG(pictureN(t, true, true), Lossy)
	if _, err := png.Decode(bytes.NewReader(clear)); err != nil {
		t.Fatal("a transparent picture wasn't kept a PNG")
	}
}

func TestOffAndJunk(t *testing.T) {
	if _, _, err := PNG(picture(t, false), Off); err != ErrNotSmaller {
		t.Fatal("off changed something")
	}
	if _, _, err := PNG([]byte("not a png"), Lossless); err == nil {
		t.Fatal("junk accepted")
	}
}
