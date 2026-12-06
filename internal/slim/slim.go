// Package slim makes a PNG smaller before it crosses to the phone, as the legacy app's ImageSlim did:
//
//   - lossless: decoded and encoded again at the best compression; not a pixel changes;
//   - lossy: a JPEG at quality 85 (far smaller, fine detail slightly softened), unless the picture has
//     transparency, which a JPEG can't hold: then lossless.
//
// The result is kept only when it is smaller.
package slim

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
)

// Modes, as stored in the imageShrink setting.
const (
	Off      = "off"
	Lossless = "lossless"
	Lossy    = "lossy"
)

// MaxInput is the largest PNG it takes on (larger ones go as they are: decoding them costs too much memory).
const MaxInput = 60 << 20

// maxPixels bounds the decoded size (a small file can claim a huge picture).
const maxPixels = 80_000_000

// ErrNotSmaller: nothing was gained; send the original.
var ErrNotSmaller = errors.New("not smaller")

// PNG makes data (a PNG) smaller. It returns the new bytes and their extension (".png" or ".jpg").
func PNG(data []byte, mode string) ([]byte, string, error) {
	if mode == Off || mode == "" {
		return nil, "", ErrNotSmaller
	}
	if len(data) > MaxInput {
		return nil, "", errors.New("too large to repack")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if cfg.Width*cfg.Height > maxPixels {
		return nil, "", errors.New("too many pixels")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if mode == Lossy && opaque(img) {
		var out bytes.Buffer
		rgba := image.NewRGBA(img.Bounds())
		draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
		if err := jpeg.Encode(&out, rgba, &jpeg.Options{Quality: 85}); err == nil && out.Len() < len(data) {
			return out.Bytes(), ".jpg", nil
		}
		// A flat picture can be smaller as a PNG than as a JPEG: then lossless.
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		return nil, "", err
	}
	if out.Len() >= len(data) {
		return nil, "", ErrNotSmaller
	}
	return out.Bytes(), ".png", nil
}

func opaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}
