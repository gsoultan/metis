package impl

import (
	"slices"
	"testing"
)

func TestNamesInCellFindsWholeUsernamesOnly(t *testing.T) {
	known := map[string]bool{"ann": true, "bob": true, "cy": true}
	cases := []struct {
		cell any
		want []string
	}{
		{"ann", []string{"ann"}},
		{`"ann"`, []string{"ann"}},
		{` "bob" `, []string{"bob"}},
		{`["ann","cy"]`, []string{"ann", "cy"}},
		{`"anne"`, nil},
		{"> 100", nil},
		{42, nil},
		{`"ann" , "ann"`, []string{"ann"}},
	}
	for _, c := range cases {
		got := namesInCell(c.cell, known)
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("namesInCell(%v) = %v, want %v", c.cell, got, c.want)
		}
	}
}
