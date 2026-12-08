package game

type Direction int32

const (
	Up Direction = iota + 1
	Down
	Left
	Right
)

func (d Direction) Valid() bool { return d >= Up && d <= Right }

func (d Direction) Delta() Point {
	switch d {
	case Up:
		return Point{0, -1}
	case Down:
		return Point{0, 1}
	case Left:
		return Point{-1, 0}
	case Right:
		return Point{1, 0}
	}
	return Point{}
}

func (d Direction) Opposite() Direction {
	switch d {
	case Up:
		return Down
	case Down:
		return Up
	case Left:
		return Right
	case Right:
		return Left
	}
	return 0
}

type Point struct{ X, Y int }

func (p Point) Add(q Point) Point { return Point{p.X + q.X, p.Y + q.Y} }

const directionCount = int(Right-Up) + 1

func (c Config) DirectionBetween(from, to Point) (Direction, bool) {
	for d := Up; d <= Right; d++ {
		if c.Wrap(from.Add(d.Delta())) == to {
			return d, true
		}
	}
	return 0, false
}
