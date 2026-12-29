package main

import (
	"strings"
	"testing"
)

func TestParseMigrateArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		args      []string
		wantCmd   string
		wantSteps int
	}{
		{name: "default up", args: nil, wantCmd: "up", wantSteps: 0},
		{name: "up", args: []string{"up"}, wantCmd: "up", wantSteps: 0},
		{name: "down defaults to one step", args: []string{"down"}, wantCmd: "down", wantSteps: 1},
		{name: "down 1", args: []string{"down", "1"}, wantCmd: "down", wantSteps: 1},
		{name: "down N", args: []string{"down", "3"}, wantCmd: "down", wantSteps: 3},
		{name: "down leading zeros", args: []string{"down", "0002"}, wantCmd: "down", wantSteps: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseMigrateArgs(tt.args)
			if err != nil {
				t.Fatalf("parseMigrateArgs(%v) error = %v", tt.args, err)
			}
			if got.command != tt.wantCmd || got.steps != tt.wantSteps {
				t.Errorf("parseMigrateArgs(%v) = %+v, want command=%s steps=%d", tt.args, got, tt.wantCmd, tt.wantSteps)
			}
		})
	}
}

func TestParseMigrateArgsErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
	}{
		{name: "up extra arg", args: []string{"up", "1"}},
		{name: "unknown command", args: []string{"sideways"}},
		{name: "uppercase command", args: []string{"UP"}},
		{name: "down zero", args: []string{"down", "0"}},
		{name: "down negative", args: []string{"down", "-1"}},
		{name: "down non numeric", args: []string{"down", "abc"}},
		{name: "down decimal", args: []string{"down", "1.5"}},
		{name: "down empty step", args: []string{"down", ""}},
		{name: "down plus sign", args: []string{"down", "+1"}},
		{name: "down whitespace", args: []string{"down", " 1"}},
		{name: "down too many args", args: []string{"down", "1", "2"}},
		{name: "down overflow", args: []string{"down", "999999999999999999999999999"}},
		{name: "down nan", args: []string{"down", "NaN"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseMigrateArgs(tt.args)
			if err == nil {
				t.Fatalf("parseMigrateArgs(%v) error = nil, want usage error", tt.args)
			}
			if !strings.Contains(err.Error(), "usage:") {
				t.Errorf("error = %q, want containing usage", err.Error())
			}
		})
	}
}

func TestParseDownSteps(t *testing.T) {
	t.Parallel()
	steps, err := parseDownSteps(nil)
	if err != nil || steps != 1 {
		t.Fatalf("parseDownSteps(nil) = %d, %v; want 1, nil", steps, err)
	}
	for _, tc := range []struct {
		args []string
		want int
	}{
		{args: []string{"1"}, want: 1},
		{args: []string{"2"}, want: 2},
		{args: []string{"10"}, want: 10},
	} {
		got, err := parseDownSteps(tc.args)
		if err != nil || got != tc.want {
			t.Errorf("parseDownSteps(%v) = %d, %v; want %d, nil", tc.args, got, err, tc.want)
		}
	}
	for _, args := range [][]string{{"0"}, {"-2"}, {"x"}, {"1", "2"}} {
		if _, err := parseDownSteps(args); err == nil || !strings.Contains(err.Error(), "usage:") {
			t.Errorf("parseDownSteps(%v) error = %v, want usage error", args, err)
		}
	}
}
