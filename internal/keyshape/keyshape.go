package keyshape

import "regexp"

const (
	Live = "live"
	Test = "test"
)

var shapes = []struct {
	kind    string
	pattern *regexp.Regexp
}{
	{Live, regexp.MustCompile(`^(sk|pk|rk)_live_`)},
	{Test, regexp.MustCompile(`^(sk|pk|rk)_test_`)},
}

func Kind(value string) string {
	for _, shape := range shapes {
		if shape.pattern.MatchString(value) {
			return shape.kind
		}
	}
	return ""
}
