package service

import "testing"

// Mjesta na kojima vrste još ima spajaju se zarezom, a zadnje s „i”.
func TestNabroji(t *testing.T) {
	for _, tc := range []struct {
		dijelovi []string
		want     string
	}{
		{nil, ""},
		{[]string{"na terenu 5 kom"}, "na terenu 5 kom"},
		{[]string{"na terenu 5 kom", "na putu 3 kom"}, "na terenu 5 kom i na putu 3 kom"},
		{[]string{"u skladištu „Osijek” 2 kom", "na terenu 5 kom", "na putu 3 kom"}, "u skladištu „Osijek” 2 kom, na terenu 5 kom i na putu 3 kom"},
	} {
		if got := nabroji(tc.dijelovi); got != tc.want {
			t.Errorf("nabroji(%q) = %q, a treba %q", tc.dijelovi, got, tc.want)
		}
	}
}
