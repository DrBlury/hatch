package brand

import "math"

// A frame is an orthographic camera looking down the negative Z axis. Rays
// start at (x,y,+infinity). Screen Y increases downwards. The geometry is in
// 42 x 36 square pixels so even a half-block terminal can render the model.
type Frame struct {
	time, top, base, lift float64
	tilt, yaw, pitch      rotation
}

type rotation struct{ sin, cos float64 }

func rotate(angle float64) rotation {
	s, c := math.Sincos(angle)
	return rotation{s, c}
}

// NewFrame animates one turn in [0,1). A small acceleration swings the cube
// past its corners and leaves the terminal prompt legible between turns.
func NewFrame(t float64) Frame {
	a := t * math.Pi * 2
	open := (1 - math.Cos(a)) * .5
	return Frame{
		time: t, top: 8.1 - 1.1*open, base: 27.9 + .9*open, lift: .76 * math.Cos(a),
		tilt:  rotate(.225 + open*.045),
		yaw:   rotate(a - .16*math.Sin(4*a) - .21),
		pitch: rotate(.28 + .1*math.Sin(a)),
	}
}

func sq(v float64) float64 { return v * v }
func tone(v float64) int   { return max(1, min(13, int(math.Round(v)))) }

// Sample a ray through the command block or the two cut ellipsoids. The
// three solids occupy disjoint heights, so no distant hit can hide a nearer one.
func (f Frame) Sample(x, y float64) Cell {
	x -= 21
	if math.Abs(y-18) < 7 {
		if c := f.block(x, y-18-f.lift); c.Char != 0 {
			return c
		}
	}
	if y < 18 {
		return f.dome(x, f.top-y)
	}
	return f.dome(x, y-f.base)
}

// dome rotates the open face toward the camera. The two halves mirror each
// other. At the cut plane, local height is zero and Z = y*cos(a)/sin(a).
func (f Frame) dome(x, y float64) Cell {
	const radius, height = 15.3, 8.05
	s, c := f.tilt.sin, f.tilt.cos
	if math.Abs(x) > radius || y < -s*radius {
		return Cell{}
	}
	r := sq(x/radius) + sq(y/(s*radius))
	if r <= 1 {
		switch {
		case r > .875:
			return Cell{'=', tone(5.2 - x*.075)}
		case r > .69:
			return Cell{'-', 2}
		case r > .54:
			return Cell{'+', 9}
		case r > .42:
			return Cell{':', 7}
		case r > .25:
			return Cell{'=', 10}
		case r > .12:
			return Cell{':', 8}
		default:
			return Cell{'@', 12}
		}
	}
	if y < 0 {
		return Cell{}
	}
	// Solve x²/R² + (yc-zs)²/H² + (ys+zc)²/R² = 1 for the near root.
	a := sq(s/height) + sq(c/radius)
	b := y * s * c * (1/sq(radius) - 1/sq(height))
	k := sq(x/radius) + sq(y*c/height) + sq(y*s/radius) - 1
	discriminant := b*b - a*k
	if discriminant < 0 {
		return Cell{}
	}
	z := (math.Sqrt(discriminant) - b) / a
	h, w := y*c-z*s, y*s+z*c
	if h < 0 {
		return Cell{}
	}
	// Apply the copper inlay in object space. Its arc follows the shell as
	// the view angle changes. Shade against the analytic surface normal.
	if math.Abs(x/radius-.44+.2*sq(h/height)) < .086 {
		return Cell{'/', tone(9 + 2*h/height)}
	}
	nx, ny, nz := x/sq(radius), h/sq(height), w/sq(radius)
	light := (-.68*nx + .4*ny + .55*nz) / math.Sqrt(nx*nx+ny*ny+nz*nz)
	gloss := math.Cos(9*math.Atan2(x, w) + f.time*2*math.Pi)
	return textured(.26 + .52*light + .09*gloss)
}

// block casts a view ray into the rotating cube's local coordinates.
// The largest lower bound and smallest upper bound along the three axes
// delimit its visible interval. A face's own UVs carry the ASCII prompt.
func (f Frame) block(x, y float64) Cell {
	const half = 4.13
	if math.Abs(x) > half*math.Sqrt2 {
		return Cell{}
	}
	u, v, p, q := f.yaw.sin, f.yaw.cos, f.pitch.sin, f.pitch.cos
	origin := [3]float64{x*v - y*p*u, y * q, x*u + y*p*v}
	dir := [3]float64{-q * u, -p, q * v}
	near, far, face := math.Inf(1), math.Inf(-1), 0
	for axis, d := range dir {
		if math.Abs(d) < 1e-8 {
			if math.Abs(origin[axis]) > half {
				return Cell{}
			}
			continue
		}
		t1, t2 := (-half-origin[axis])/d, (half-origin[axis])/d
		if end := max(t1, t2); end < near {
			near, face = end, axis
		}
		far = max(far, min(t1, t2))
	}
	if near < far {
		return Cell{}
	}
	h := (origin[(face+1)%3] + near*dir[(face+1)%3]) / half
	w := (origin[(face+2)%3] + near*dir[(face+2)%3]) / half
	if face == 1 {
		if max(math.Abs(h), math.Abs(w)) > .89 {
			return Cell{'#', 12}
		}
		return Cell{'%', 11}
	}
	if face == 2 {
		h, w = w, h
	}
	if face == 0 && dir[face] > 0 || face == 2 && dir[face] < 0 {
		w = -w
	}
	if math.Abs(h) > .86 || math.Abs(w) > .87 {
		return Cell{'#', tone(10 + dir[face]*dir[face] - h)}
	}
	if math.Abs(dir[face]) < .48 {
		return Cell{'+', 8}
	}
	if math.Abs(h) < .46 && math.Abs(w+.8*math.Abs(h)+.20) < .13 {
		return Cell{'@', 13}
	}
	if h > .25 && h < .48 && w > .04 && w < .65 {
		return Cell{'_', 13}
	}
	if math.Abs(dir[face]) < .64 {
		return Cell{'+', 8}
	}
	return Cell{':', 9}
}

// Spark samples a particle once per terminal cell, never twice on its two
// half-block rows. The larger banner has room for a wider particle field.
func (f Frame) Spark(x, y int) byte {
	for i, p := range sparks {
		if x != p[0] {
			continue
		}
		k := math.Mod(2*f.time+float64(i)*.618, 1)
		if y != p[1]+int(math.Round(.8*math.Sin(k*math.Pi*2))) {
			continue
		}
		switch {
		case k < .24:
			return '*'
		case k < .62:
			return '+'
		default:
			return '.'
		}
	}
	return 0
}

var sparks = [...][2]int{{4, 5}, {8, 8}, {35, 8}, {37, 4}, {30, 2}, {6, 14}, {32, 15}, {12, 2}, {29, 11}, {11, 11}, {38, 12}, {3, 10}, {36, 2}}
