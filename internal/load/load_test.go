package load

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// withOrientation inserts an EXIF segment after the start of a JPEG.
func withOrientation(jpg []byte, o uint16, order binary.AppendByteOrder, mark string) []byte {
	t := order.AppendUint16([]byte(mark), 42)
	t = order.AppendUint32(t, 8)
	t = order.AppendUint16(t, 1)
	t = order.AppendUint16(t, 0x0112)
	t = order.AppendUint16(t, 3)
	t = order.AppendUint32(t, 1)
	t = order.AppendUint16(t, o)
	t = append(t, 0, 0, 0, 0, 0, 0)
	seg := append([]byte("Exif\x00\x00"), t...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, 0xff, 0xe1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(seg)+2))
	return append(append(out, seg...), jpg[2:]...)
}

func TestOrientation(t *testing.T) {
	// A 48 x 32 image with a dark top left corner.
	img := image.NewGray(image.Rect(0, 0, 48, 32))
	for i := range img.Pix {
		if img.Pix[i] = 240; i%48 < 16 && i/48 < 16 {
			img.Pix[i] = 10
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	// Where the stored top left corner belongs for each orientation.
	want := map[uint16][2]int{1: {0, 0}, 2: {1, 0}, 3: {1, 1}, 4: {0, 1}, 5: {0, 0}, 6: {1, 0}, 7: {1, 1}, 8: {0, 1}}
	for o, corner := range want {
		for mark, order := range map[string]binary.AppendByteOrder{"II": binary.LittleEndian, "MM": binary.BigEndian} {
			got, err := Decode(withOrientation(buf.Bytes(), o, order, mark))
			if err != nil {
				t.Fatal(err)
			}
			w, h := got.Bounds().Dx(), got.Bounds().Dy()
			if o >= 5 && (w != 32 || h != 48) || o < 5 && (w != 48 || h != 32) {
				t.Errorf("orientation %d: size %dx%d", o, w, h)
			}
			for cy := range 2 {
				for cx := range 2 {
					v := color.GrayModel.Convert(got.At(5+cx*(w-11), 5+cy*(h-11))).(color.Gray).Y
					if dark := v < 100; dark != (cx == corner[0] && cy == corner[1]) {
						t.Errorf("orientation %d %s: corner (%d,%d) is %d", o, mark, cx, cy, v)
					}
				}
			}
		}
	}
}

func FuzzOrientation(f *testing.F) {
	f.Add(withOrientation([]byte{0xff, 0xd8, 0xff, 0xda}, 6, binary.LittleEndian, "II"))
	f.Fuzz(func(t *testing.T, d []byte) {
		if o := orientation(d); o < 1 || o > 8 {
			t.Errorf("orientation %d", o)
		}
	})
}
