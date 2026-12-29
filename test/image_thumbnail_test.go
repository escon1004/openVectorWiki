package test

import (
	"image"
	"image/color"
	"testing"

	"opennamu/route"
)

func Test_image_thumbnail_resize(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 8; x++ {
			value := uint8((x + y) % 2 * 200)
			source.SetRGBA(x, y, color.RGBA{value, value, value, 255})
		}
	}
	result := route.Resize_image(source, 4, 2)
	if got := result.RGBAAt(1, 1); got != (color.RGBA{100, 100, 100, 255}) {
		t.Fatalf("pixel = %v, want the average", got)
	}
	if !result.Opaque() {
		t.Fatal("an opaque image became transparent")
	}
	if got := route.Search_thumbnail_url("/image/a.png.cache_v3", 512); got != "/thumbnail/512/a.png.cache_v3" {
		t.Fatalf("url = %s", got)
	}
}
