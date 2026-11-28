package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func cronField(raw string, lo, hi int) (map[int]bool, error) {
	out := map[int]bool{}
	for _, part := range strings.Split(raw, ",") {
		step := 1
		if base, stride, ok := strings.Cut(part, "/"); ok {
			part = base
			n, err := strconv.Atoi(stride)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("invalid step %q", stride)
			}
			step = n
		}
		start, end := lo, hi
		if part != "*" {
			if a, b, ok := strings.Cut(part, "-"); ok {
				var err error
				start, err = strconv.Atoi(a)
				if err != nil {
					return nil, fmt.Errorf("invalid value %q", a)
				}
				end, err = strconv.Atoi(b)
				if err != nil {
					return nil, fmt.Errorf("invalid value %q", b)
				}
			} else {
				n, err := strconv.Atoi(part)
				if err != nil {
					return nil, fmt.Errorf("invalid value %q", part)
				}
				start, end = n, n
			}
		}
		if start < lo || end > hi || start > end {
			return nil, fmt.Errorf("value %q out of range", raw)
		}
		for v := start; v <= end; v += step {
			out[v] = true
		}
	}
	return out, nil
}

func nextCron(expr string, from time.Time) (time.Time, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return time.Time{}, fmt.Errorf("invalid cron %q (need: minute hour day month weekday)", expr)
	}
	limits := [][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	sets := make([]map[int]bool, 5)
	for i, field := range fields {
		set, err := cronField(field, limits[i][0], limits[i][1])
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid cron %q: %w", expr, err)
		}
		sets[i] = set
	}
	if sets[4][7] {
		sets[4][0] = true
	}
	t := from.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < 366*24*60; i++ {
		if sets[0][t.Minute()] && sets[1][t.Hour()] && sets[2][t.Day()] &&
			sets[3][int(t.Month())] && sets[4][int(t.Weekday())] {
			return t, nil
		}
		t = t.Add(time.Minute)
	}
	return time.Time{}, fmt.Errorf("cron %q has no match in the next year", expr)
}
