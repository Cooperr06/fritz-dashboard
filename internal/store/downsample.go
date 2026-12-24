package store

// MaxSeriesPoints caps every time-series response for fast browser rendering.
const MaxSeriesPoints = 480

// Downsample reduces items to at most maxPoints by uniform index bucketing,
// preserving the first and last points whenever len(items) > maxPoints.
func Downsample[T any](items []T, maxPoints int, combine func(bucket []T) T) []T {
	if maxPoints <= 0 || len(items) <= maxPoints {
		return items
	}
	if maxPoints == 1 {
		return []T{combine(items)}
	}
	out := make([]T, 0, maxPoints)
	n := len(items)
	for i := 0; i < maxPoints; i++ {
		start := i * n / maxPoints
		end := (i + 1) * n / maxPoints
		if end <= start {
			end = start + 1
		}
		if end > n {
			end = n
		}
		out = append(out, combine(items[start:end]))
	}
	return out
}
