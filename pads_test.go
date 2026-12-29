package main

import (
	"slices"
	"testing"
)

func TestParseBitmap(t *testing.T) {
	for in, want := range map[string][]int{
		"":                      nil,
		"0":                     nil,
		"3":                     {0, 1},
		"10000030000":           {16, 17, 40},
		"1 0 0 0 0":             {256}, // low words are zero, not missing
		"1000000000000 0 0 0 0": {btnSouth},
	} {
		if got := parseBitmap(in); !slices.Equal(got, want) {
			t.Errorf("parseBitmap(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestParseUdevTags(t *testing.T) {
	tags := parseUdevTags("I:123\nE:ID_INPUT=1\nE:NAME=a=b\nG:seat\n")
	if len(tags) != 2 || tags["ID_INPUT"] != "1" || tags["NAME"] != "a=b" {
		t.Errorf("got %v", tags)
	}
}

func TestIsRelevant(t *testing.T) {
	for in, want := range map[string]bool{
		"libudev\x00\xfe\xed\xca\xfeACTION=add\x00SUBSYSTEM=input\x00": true,
		"libudev\x00\xfe\xed\xca\xfeSUBSYSTEM=usb\x00ACTION=add\x00":   true,
		"libudev\x00\xfe\xed\xca\xfeACTION=add\x00SUBSYSTEM=block\x00": false,
	} {
		if got := isRelevant([]byte(in)); got != want {
			t.Errorf("isRelevant(%q) = %v", in, got)
		}
	}
}

func TestOverallState(t *testing.T) {
	good, bad := Device{Kind: KindPad, OK: true}, Device{Kind: KindPad}
	fake := Device{Kind: KindImpostor, OK: true}
	for _, c := range []struct {
		devices []Device
		want    state
	}{
		{nil, stateNone},
		{[]Device{fake}, stateNone},
		{[]Device{good, fake}, stateOK},
		{[]Device{good, bad}, stateWarn},
	} {
		if got := overallState(c.devices); got != c.want {
			t.Errorf("overallState(%v) = %v, want %v", c.devices, got, c.want)
		}
	}
}
