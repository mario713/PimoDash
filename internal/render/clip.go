package render

import "image"

type vertex struct {
	x, y float64
}

func vertices(points []image.Point) []vertex {
	converted := make([]vertex, len(points))
	for i, point := range points {
		converted[i] = vertex{x: float64(point.X), y: float64(point.Y)}
	}
	return converted
}

type window struct {
	minX, minY, maxX, maxY float64
}

func windowAround(area image.Rectangle, margin int) window {
	grown := area.Inset(-margin)
	return window{minX: float64(grown.Min.X), minY: float64(grown.Min.Y), maxX: float64(grown.Max.X), maxY: float64(grown.Max.Y)}
}

func (w window) holds(v vertex) bool {
	return v.x >= w.minX && v.x <= w.maxX && v.y >= w.minY && v.y <= w.maxY
}

func (w window) holdsAll(points []vertex) bool {
	for _, point := range points {
		if !w.holds(point) {
			return false
		}
	}
	return true
}

func (w window) clamp(v vertex) vertex {
	return vertex{x: min(max(v.x, w.minX), w.maxX), y: min(max(v.y, w.minY), w.maxY)}
}

func (w window) clipSegment(a, b vertex) (from, to vertex, visible bool) {
	dx, dy := b.x-a.x, b.y-a.y
	enter, leave := 0.0, 1.0
	for _, edge := range [...]struct{ direction, distance float64 }{
		{-dx, a.x - w.minX},
		{dx, w.maxX - a.x},
		{-dy, a.y - w.minY},
		{dy, w.maxY - a.y},
	} {
		switch {
		case edge.direction == 0:
			if edge.distance < 0 {
				return vertex{}, vertex{}, false
			}
		case edge.direction < 0:
			enter = max(enter, edge.distance/edge.direction)
		default:
			leave = min(leave, edge.distance/edge.direction)
		}
	}
	if enter > leave {
		return vertex{}, vertex{}, false
	}
	from, to = a, b
	if enter > 0 {
		from = w.clamp(vertex{x: a.x + enter*dx, y: a.y + enter*dy})
	}
	if leave < 1 {
		to = w.clamp(vertex{x: a.x + leave*dx, y: a.y + leave*dy})
	}
	return from, to, true
}

type run struct {
	points []vertex
	closed bool
}

func (w window) clipPath(points []vertex, closed bool) []run {
	if w.holdsAll(points) {
		return []run{{points: points, closed: closed}}
	}
	if closed {
		points = append(points[:len(points):len(points)], points[0])
	}
	var (
		runs    []run
		current []vertex
	)
	finish := func() {
		if len(current) > 0 {
			runs = append(runs, run{points: current})
			current = nil
		}
	}
	for i := 1; i < len(points); i++ {
		from, to, visible := w.clipSegment(points[i-1], points[i])
		if !visible {
			finish()
			continue
		}
		if len(current) == 0 {
			current = append(current, from)
		}
		current = append(current, to)
		if to != points[i] {
			finish()
		}
	}
	finish()
	if closed && len(runs) > 1 {
		first, last := runs[0].points, runs[len(runs)-1].points
		if first[0] == points[0] && last[len(last)-1] == points[0] {
			runs[len(runs)-1].points = append(last, first[1:]...)
			runs = runs[1:]
		}
	}
	return runs
}

type boundary struct {
	vertical bool
	at       float64
	upper    bool
}

func (b boundary) holds(v vertex) bool {
	coordinate := v.y
	if b.vertical {
		coordinate = v.x
	}
	if b.upper {
		return coordinate <= b.at
	}
	return coordinate >= b.at
}

func (b boundary) cross(from, to vertex) vertex {
	if b.vertical {
		return vertex{x: b.at, y: from.y + (to.y-from.y)*(b.at-from.x)/(to.x-from.x)}
	}
	return vertex{x: from.x + (to.x-from.x)*(b.at-from.y)/(to.y-from.y), y: b.at}
}

func (b boundary) clipRing(ring []vertex) []vertex {
	var kept []vertex
	for i, current := range ring {
		previous := ring[(i+len(ring)-1)%len(ring)]
		switch inside, wasInside := b.holds(current), b.holds(previous); {
		case inside && wasInside:
			kept = append(kept, current)
		case inside:
			kept = append(kept, b.cross(previous, current), current)
		case wasInside:
			kept = append(kept, b.cross(previous, current))
		}
	}
	return kept
}

func (w window) clipRing(ring []vertex) []vertex {
	if w.holdsAll(ring) {
		return ring
	}
	for _, edge := range [...]boundary{
		{vertical: true, at: w.minX},
		{vertical: true, at: w.maxX, upper: true},
		{at: w.minY},
		{at: w.maxY, upper: true},
	} {
		ring = edge.clipRing(ring)
	}
	return ring
}
