package brand

import "testing"

func TestMaskFitsHalfBlocks(t *testing.T) {
	if len(Mask) != 10 {
		t.Fatalf("got %d rows", len(Mask))
	}
	for y, row := range Mask {
		if len(row) != 42 {
			t.Fatalf("mask row %d has %d columns", y, len(row))
		}
		for _, c := range row {
			if c != '#' && c != ' ' {
				t.Fatalf("bad mask character %q", c)
			}
		}
	}
}

func TestCapsuleLoop(t *testing.T) {
	first := NewFrame(0)
	moved := 0
	for i := range 121 {
		f := NewFrame(float64(i) / 120)
		for y := range 36 {
			for x := range 42 {
				u, v := float64(x)+.5, float64(y)+.5
				c := f.Sample(u, v)
				if c.Shade < 0 || c.Shade >= len(Dark) || c.Shade >= len(Light) || (c.Shade == 0) != (c.Char == 0) || c.Char != 0 && (c.Char < ' ' || c.Char > '~') {
					t.Fatalf("invalid sample %+v at frame %d, pixel %d,%d", c, i, x, y)
				}
				if i == 120 && c != first.Sample(u, v) {
					t.Fatalf("loop seam at %d,%d", x, y)
				}
				if i == 60 && c != first.Sample(u, v) {
					moved++
				}
			}
		}
	}
	if moved < 100 {
		t.Fatalf("only %d capsule cells changed at the midpoint", moved)
	}
}
