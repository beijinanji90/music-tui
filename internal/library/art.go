package library

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// ArtSize is the edge of the square cover thumbnail used by the now-playing
// mosaic (24×24 pixels → 12 rows of half-block glyphs).
const ArtSize = 24

// ErrNoArt means the file carries no usable embedded picture.
var ErrNoArt = errors.New("library: no embedded cover")

// Art is a tiny square RGB thumbnail of a cover image, row-major.
type Art struct {
	W, H int
	Pix  []color.RGBA
}

// LoadCover returns the embedded cover art of path as an ArtSize×ArtSize
// thumbnail. Thumbnails are cached as PNG under cacheDir/covers, keyed by file
// path, size and mtime, so decoding large JPEGs happens only once per track.
func LoadCover(path, cacheDir string) (*Art, error) {
	cacheFile := ""
	if cacheDir != "" {
		if st, err := os.Stat(path); err == nil {
			cacheFile = filepath.Join(cacheDir, "covers", coverKey(path, st.Size(), st.ModTime().UnixNano())+".png")
			if a := readArtPNG(cacheFile); a != nil {
				return a, nil
			}
		}
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	md, ok := readTagMetadata(f)
	if !ok {
		return nil, ErrNoArt
	}
	pic := md.Picture()
	if pic == nil || len(pic.Data) == 0 {
		return nil, ErrNoArt
	}
	img, _, err := image.Decode(bytes.NewReader(pic.Data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoArt, err)
	}
	art := artFromImage(img)
	if cacheFile != "" {
		_ = saveArtPNG(filepath.Dir(cacheFile), cacheFile, art)
	}
	return art, nil
}

func coverKey(path string, size, mtime int64) string {
	h := sha1.Sum([]byte(fmt.Sprintf("v1|%d|%s|%d|%d", ArtSize, path, size, mtime)))
	return hex.EncodeToString(h[:])
}

// artFromImage center-crops img to a square, scales it to ArtSize with
// Catmull-Rom, and flattens any transparency onto the app background colour.
func artFromImage(img image.Image) *Art {
	b := img.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	if side <= 0 {
		return emptyArt()
	}
	crop := image.Rect(0, 0, side, side).Add(image.Pt(
		b.Min.X+(b.Dx()-side)/2,
		b.Min.Y+(b.Dy()-side)/2,
	))
	dst := image.NewRGBA(image.Rect(0, 0, ArtSize, ArtSize))
	xdraw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{14, 16, 20, 255}}, image.Point{}, xdraw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, crop, xdraw.Over, nil)
	return artFromRGBA(dst)
}

func emptyArt() *Art {
	a := &Art{W: ArtSize, H: ArtSize, Pix: make([]color.RGBA, ArtSize*ArtSize)}
	for i := range a.Pix {
		a.Pix[i] = color.RGBA{14, 16, 20, 255}
	}
	return a
}

func artFromRGBA(img *image.RGBA) *Art {
	a := &Art{W: ArtSize, H: ArtSize, Pix: make([]color.RGBA, ArtSize*ArtSize)}
	for y := 0; y < ArtSize; y++ {
		for x := 0; x < ArtSize; x++ {
			c := img.RGBAAt(x, y)
			c.A = 255
			a.Pix[y*ArtSize+x] = c
		}
	}
	return a
}

func readArtPNG(path string) *Art {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil
	}
	if img.Bounds().Dx() != ArtSize || img.Bounds().Dy() != ArtSize {
		return nil
	}
	rgba := image.NewRGBA(image.Rect(0, 0, ArtSize, ArtSize))
	xdraw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, xdraw.Src)
	return artFromRGBA(rgba)
}

func saveArtPNG(dir, path string, a *Art) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, a.W, a.H))
	for y := 0; y < a.H; y++ {
		for x := 0; x < a.W; x++ {
			img.SetRGBA(x, y, a.Pix[y*a.W+x])
		}
	}
	tmp, err := os.CreateTemp(dir, ".cover-*.png")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if err := png.Encode(tmp, img); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
