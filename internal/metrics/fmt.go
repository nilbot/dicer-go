package metrics

import (
	"fmt"
	"io"
)

func fprintf(w io.Writer, format string, args ...interface{}) (int, error) {
	return fmt.Fprintf(w, format, args...)
}
