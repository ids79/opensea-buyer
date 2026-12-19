package metrics

type Status string

func (s Status) String() string {
	return string(s)
}

const (
	Ok    Status = "ok"
	Error Status = "error"
)

//nolint:gochecknoglobals
var buckets = []float64{0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 1, 1.1, 1.2, 1.3, 1.4, 1.5}
