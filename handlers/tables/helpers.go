package tables

import (
	"strconv"
	"strings"
)

func intOr(val string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(val))
	if err != nil {
		return def
	}
	return n
}
