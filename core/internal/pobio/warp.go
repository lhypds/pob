package pobio

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"
	"runtime"
	"sync"
)

// The straightening. A webcam pointed at a monitor sees a trapezoid — the near
// edge wider than the far one, the whole thing a little bowed by the lens — and
// what the agent wants is the monitor as its own screen would draw it: a
// rectangle of exactly the monitor's resolution, so a position read off the
// frame is a position on that screen.
//
// Two models stacked, the ones any computer-vision library would reach for:
//
//   - A homography (perspective transform) from the output rectangle to the
//     four corners the user marked in the camera picture. Four points fix it
//     exactly — eight unknowns, eight equations — which is why the dialog asks
//     for the corners and nothing more.
//   - Radial lens distortion, the Brown–Conrady r² and r⁴ terms, applied around
//     the picture's centre. Most webcams are wide enough to need the first.
//
// The mapping runs backwards — for every output pixel, where in the camera
// picture it came from — and samples there bilinearly, so there are no holes
// and no stretching artefacts. Pure Go, in parallel across the rows: a
// 1920×1080 frame takes a few milliseconds on anything recent.

// Homography is the 3×3 matrix, row-major, taking (u, v, 1) in one picture to
// (x, y, w) in another; the point is (x/w, y/w).
type Homography [9]float64

// Apply maps one point through.
func (h Homography) Apply(u, v float64) (float64, float64) {
	w := h[6]*u + h[7]*v + h[8]
	if w == 0 {
		w = 1e-12
	}
	return (h[0]*u + h[1]*v + h[2]) / w, (h[3]*u + h[4]*v + h[5]) / w
}

// SolveHomography finds the matrix taking each src[i] to dst[i]. Four
// correspondences, as the Direct Linear Transform sets them up: each pair gives
// two linear equations in the eight free entries (the ninth is fixed at 1), and
// the 8×8 system is solved by Gaussian elimination with partial pivoting.
func SolveHomography(src, dst [4]Point) (Homography, error) {
	var a [8][9]float64 // augmented: 8 unknowns and the right-hand side
	for i := 0; i < 4; i++ {
		x, y := src[i].X, src[i].Y
		X, Y := dst[i].X, dst[i].Y
		a[2*i] = [9]float64{x, y, 1, 0, 0, 0, -X * x, -X * y, X}
		a[2*i+1] = [9]float64{0, 0, 0, x, y, 1, -Y * x, -Y * y, Y}
	}
	for col := 0; col < 8; col++ {
		pivot := col
		for r := col + 1; r < 8; r++ {
			if math.Abs(a[r][col]) > math.Abs(a[pivot][col]) {
				pivot = r
			}
		}
		if math.Abs(a[pivot][col]) < 1e-12 {
			return Homography{}, errors.New("the four corners do not make a quadrilateral")
		}
		a[col], a[pivot] = a[pivot], a[col]
		for r := 0; r < 8; r++ {
			if r == col {
				continue
			}
			f := a[r][col] / a[col][col]
			if f == 0 {
				continue
			}
			for k := col; k < 9; k++ {
				a[r][k] -= f * a[col][k]
			}
		}
	}
	var h Homography
	for i := 0; i < 8; i++ {
		h[i] = a[i][8] / a[i][i]
	}
	h[8] = 1
	return h, nil
}

// Lens is the radial distortion of the camera, around the picture's centre.
// r is measured in units of half the picture's diagonal, so K1 means the same
// thing at every resolution.
type Lens struct {
	K1, K2 float64
	// W and H are the distorted picture's size.
	W, H float64
}

func (l Lens) norm() float64 { return 0.5 * math.Hypot(l.W, l.H) }

// Distort takes an ideal (undistorted) position to where the lens actually put
// it in the picture.
func (l Lens) Distort(x, y float64) (float64, float64) {
	if l.K1 == 0 && l.K2 == 0 {
		return x, y
	}
	cx, cy, n := l.W/2, l.H/2, l.norm()
	dx, dy := (x-cx)/n, (y-cy)/n
	r2 := dx*dx + dy*dy
	f := 1 + l.K1*r2 + l.K2*r2*r2
	return cx + dx*f*n, cy + dy*f*n
}

// Undistort is the way back, for the corners the user marked on the distorted
// picture: a few Newton steps on the radius, which converges at once for any
// lens a webcam has.
func (l Lens) Undistort(x, y float64) (float64, float64) {
	if l.K1 == 0 && l.K2 == 0 {
		return x, y
	}
	cx, cy, n := l.W/2, l.H/2, l.norm()
	dx, dy := (x-cx)/n, (y-cy)/n
	rd := math.Hypot(dx, dy)
	if rd == 0 {
		return x, y
	}
	ru := rd
	for i := 0; i < 20; i++ {
		r2 := ru * ru
		f := ru*(1+l.K1*r2+l.K2*r2*r2) - rd
		df := 1 + 3*l.K1*r2 + 5*l.K2*r2*r2
		if df == 0 {
			break
		}
		step := f / df
		ru -= step
		if math.Abs(step) < 1e-9 {
			break
		}
	}
	s := ru / rd
	return cx + dx*s*n, cy + dy*s*n
}

// Warp straightens src: the quadrilateral at corners (top-left, top-right,
// bottom-right, bottom-left, in src's pixels) becomes a w×h picture, the lens
// undone on the way.
func Warp(src *image.RGBA, corners [4]Point, lens Lens, w, h int) (*image.RGBA, error) {
	if w <= 0 || h <= 0 {
		return nil, errors.New("the output has no size")
	}
	// The corners were marked on the distorted picture; the homography is
	// between ideal planes, so they go through the lens backwards first. Then
	// every output pixel maps to an ideal camera position, and the lens puts
	// that back where the camera actually recorded it.
	var ideal [4]Point
	for i, c := range corners {
		x, y := lens.Undistort(c.X, c.Y)
		ideal[i] = Point{x, y}
	}
	fw, fh := float64(w), float64(h)
	rect := [4]Point{{0, 0}, {fw, 0}, {fw, fh}, {0, fh}}
	hm, err := SolveHomography(rect, ideal)
	if err != nil {
		return nil, err
	}

	out := image.NewRGBA(image.Rect(0, 0, w, h))
	parallelRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := out.Pix[y*out.Stride : y*out.Stride+w*4]
			v := float64(y) + 0.5
			for x := 0; x < w; x++ {
				ix, iy := hm.Apply(float64(x)+0.5, v)
				sx, sy := lens.Distort(ix, iy)
				sampleBilinear(src, sx-0.5, sy-0.5, row[x*4:x*4+4])
			}
		}
	})
	return out, nil
}

// sampleBilinear reads src at a fractional position into dst (RGBA). Outside
// the picture is black: the output rectangle may reach past the camera's edge
// when a corner was marked near one, and black there is the honest answer.
func sampleBilinear(src *image.RGBA, x, y float64, dst []byte) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	if x0 < -1 || y0 < -1 || x0 >= w || y0 >= h {
		dst[0], dst[1], dst[2], dst[3] = 0, 0, 0, 255
		return
	}
	fx := x - float64(x0)
	fy := y - float64(y0)
	x1, y1 := x0+1, y0+1
	// Clamp the four taps to the picture: the half-pixel border is sampled
	// from the edge rather than from black, which keeps the edge pixels full.
	cx0, cy0 := clampInt(x0, 0, w-1), clampInt(y0, 0, h-1)
	cx1, cy1 := clampInt(x1, 0, w-1), clampInt(y1, 0, h-1)
	p00 := src.Pix[cy0*src.Stride+cx0*4:]
	p10 := src.Pix[cy0*src.Stride+cx1*4:]
	p01 := src.Pix[cy1*src.Stride+cx0*4:]
	p11 := src.Pix[cy1*src.Stride+cx1*4:]
	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy
	for c := 0; c < 3; c++ {
		v := float64(p00[c])*w00 + float64(p10[c])*w10 + float64(p01[c])*w01 + float64(p11[c])*w11
		dst[c] = uint8(v + 0.5)
	}
	dst[3] = 255
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// parallelRows runs fn over [0, h) in bands, one goroutine per CPU.
func parallelRows(h int, fn func(y0, y1 int)) {
	n := runtime.NumCPU()
	if n > 16 {
		n = 16
	}
	if h < 64 || n <= 1 {
		fn(0, h)
		return
	}
	band := (h + n - 1) / n
	var wg sync.WaitGroup
	for y := 0; y < h; y += band {
		y1 := y + band
		if y1 > h {
			y1 = h
		}
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			fn(a, b)
		}(y, y1)
	}
	wg.Wait()
}

// ToRGBA is img as the one pixel layout everything here reads, copied unless
// it already is one.
func ToRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}

// Resize shrinks src to w×h by averaging the source pixels under each output
// pixel — a box filter, which is what a downscale wants: bilinear alone drops
// most of the pixels on a 3× shrink and aliases the text on a screen into
// moiré. Never used to grow a picture.
func Resize(src *image.RGBA, w, h int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if w <= 0 || h <= 0 || (w == sw && h == sh) {
		return src
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	xs := float64(sw) / float64(w)
	ys := float64(sh) / float64(h)
	parallelRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sy0 := int(float64(y) * ys)
			sy1 := int(float64(y+1) * ys)
			if sy1 <= sy0 {
				sy1 = sy0 + 1
			}
			if sy1 > sh {
				sy1 = sh
			}
			for x := 0; x < w; x++ {
				sx0 := int(float64(x) * xs)
				sx1 := int(float64(x+1) * xs)
				if sx1 <= sx0 {
					sx1 = sx0 + 1
				}
				if sx1 > sw {
					sx1 = sw
				}
				var r, g, b, n int
				for yy := sy0; yy < sy1; yy++ {
					row := src.Pix[yy*src.Stride:]
					for xx := sx0; xx < sx1; xx++ {
						p := row[xx*4 : xx*4+3]
						r += int(p[0])
						g += int(p[1])
						b += int(p[2])
						n++
					}
				}
				o := out.Pix[y*out.Stride+x*4 : y*out.Stride+x*4+4]
				o[0], o[1], o[2], o[3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
			}
		}
	})
	return out
}

// Crop cuts rect out of src, clamped to the picture — a crop running past the
// edge gives the part that exists, as the shells do.
func Crop(src *image.RGBA, rect image.Rectangle) *image.RGBA {
	rect = rect.Intersect(src.Bounds())
	if rect.Empty() {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	out := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(out, out.Bounds(), src, rect.Min, draw.Src)
	return out
}

// The arrow the frame carries where the virtual cursor is — the same shape the
// shells draw, as a mask: '#' is black, '.' is the white outline.
var cursorMask = []string{
	".           ",
	"..          ",
	".#.         ",
	".##.        ",
	".###.       ",
	".####.      ",
	".#####.     ",
	".######.    ",
	".#######.   ",
	".########.  ",
	".#####.....",
	".##.##.     ",
	".#. .##.    ",
	"..  .##.    ",
	".    .##.   ",
	"     .##.   ",
	"      ...   ",
}

// DrawCursor paints the arrow with its tip at (x, y), scaled so it stands
// about the height the machine draws its own pointer at — 44 px on a 2×
// capture, the shells' number, times however much the picture was shrunk.
func DrawCursor(dst *image.RGBA, x, y float64, factor float64) {
	scale := 44.0 * factor / float64(len(cursorMask))
	if scale < 0.5 {
		scale = 0.5
	}
	black := color.RGBA{0, 0, 0, 255}
	white := color.RGBA{255, 255, 255, 255}
	b := dst.Bounds()
	for row, line := range cursorMask {
		for col, ch := range line {
			var c color.RGBA
			switch ch {
			case '#':
				c = black
			case '.':
				c = white
			default:
				continue
			}
			x0 := int(x + float64(col)*scale)
			y0 := int(y + float64(row)*scale)
			x1 := int(x + float64(col+1)*scale)
			y1 := int(y + float64(row+1)*scale)
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if y1 <= y0 {
				y1 = y0 + 1
			}
			for py := y0; py < y1; py++ {
				for px := x0; px < x1; px++ {
					if (image.Point{px, py}).In(b) {
						dst.SetRGBA(px, py, c)
					}
				}
			}
		}
	}
}

// DetectScreen guesses where the monitor is in a camera picture: the four
// corners of the largest bright region, as fractions of the picture.
//
// A lit screen is nearly always the brightest large thing a webcam pointed at
// one can see, which is enough for a guess the user then nudges. The picture is
// shrunk, thresholded between its dark and bright halves (Otsu's method), the
// biggest connected bright patch is kept, and its corners are the points of it
// furthest along each diagonal — the standard trick for a convex blob that is
// roughly a rectangle.
func DetectScreen(src *image.RGBA) ([4]Point, error) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw < 8 || sh < 8 {
		return [4]Point{}, errors.New("the picture is too small")
	}
	// Work on a picture no wider than 320: the blob is big, and so is the
	// saving.
	w := sw
	h := sh
	if w > 320 {
		h = sh * 320 / sw
		w = 320
	}
	small := Resize(src, w, h)
	lum := make([]uint8, w*h)
	var hist [256]int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := small.Pix[y*small.Stride+x*4 : y*small.Stride+x*4+3]
			l := (299*int(p[0]) + 587*int(p[1]) + 114*int(p[2])) / 1000
			lum[y*w+x] = uint8(l)
			hist[l]++
		}
	}
	threshold := otsu(hist, w*h)

	// The largest connected bright component, by flood fill.
	label := make([]int32, w*h)
	bestSize, bestLabel := 0, int32(0)
	var stack []int
	next := int32(1)
	for i := range lum {
		if label[i] != 0 || int(lum[i]) < threshold {
			continue
		}
		size := 0
		stack = append(stack[:0], i)
		label[i] = next
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			size++
			px, py := p%w, p/w
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nx, ny := px+d[0], py+d[1]
				if nx < 0 || ny < 0 || nx >= w || ny >= h {
					continue
				}
				q := ny*w + nx
				if label[q] == 0 && int(lum[q]) >= threshold {
					label[q] = next
					stack = append(stack, q)
				}
			}
		}
		if size > bestSize {
			bestSize, bestLabel = size, next
		}
		next++
	}
	if bestSize < w*h/50 {
		return [4]Point{}, errors.New("no bright region large enough to be a screen")
	}

	// Corners: extremes of x+y (top-left, bottom-right) and x−y (top-right,
	// bottom-left) over the blob's pixels.
	tl, tr, br, bl := Point{}, Point{}, Point{}, Point{}
	minSum, maxSum := math.Inf(1), math.Inf(-1)
	minDiff, maxDiff := math.Inf(1), math.Inf(-1)
	for i, l := range label {
		if l != bestLabel {
			continue
		}
		x, y := float64(i%w), float64(i/w)
		if s := x + y; s < minSum {
			minSum, tl = s, Point{x, y}
		}
		if s := x + y; s > maxSum {
			maxSum, br = s, Point{x, y}
		}
		if d := x - y; d > maxDiff {
			maxDiff, tr = d, Point{x, y}
		}
		if d := x - y; d < minDiff {
			minDiff, bl = d, Point{x, y}
		}
	}
	// Back to fractions of the full picture; the half-pixel puts each corner on
	// the outer edge of the pixel it was found in.
	norm := func(p Point, dx, dy float64) Point {
		return Point{(p.X + dx) / float64(w), (p.Y + dy) / float64(h)}
	}
	return [4]Point{norm(tl, 0, 0), norm(tr, 1, 0), norm(br, 1, 1), norm(bl, 0, 1)}, nil
}

// otsu is the threshold splitting a histogram into two classes with the least
// variance inside them.
func otsu(hist [256]int, total int) int {
	var sum float64
	for i, n := range hist {
		sum += float64(i * n)
	}
	var sumB float64
	var wB int
	best, threshold := 0.0, 128
	for i, n := range hist {
		wB += n
		if wB == 0 {
			continue
		}
		wF := total - wB
		if wF == 0 {
			break
		}
		sumB += float64(i * n)
		mB := sumB / float64(wB)
		mF := (sum - sumB) / float64(wF)
		between := float64(wB) * float64(wF) * (mB - mF) * (mB - mF)
		if between > best {
			best, threshold = between, i
		}
	}
	return threshold
}
