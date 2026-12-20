package models

import "testing"

// Oblik uz broj ide po zadnjoj znamenki, osim druge desetice (11–14) svake
// stotine. Na stranicama je pisalo „21 očitanja”, „2 ispravaka” i
// „1 listova”.
func TestUzBrojHR(t *testing.T) {
	for _, s := range []struct {
		n    int
		zeli string
	}{
		{0, "očitanja"}, {1, "očitanje"}, {2, "očitanja"}, {4, "očitanja"}, {5, "očitanja"},
		{11, "očitanja"}, {12, "očitanja"}, {14, "očitanja"}, {21, "očitanje"}, {22, "očitanja"},
		{25, "očitanja"}, {101, "očitanje"}, {111, "očitanja"}, {-1, "očitanje"},
	} {
		if got := UzBrojHR(s.n, "očitanje", "očitanja", "očitanja"); got != s.zeli {
			t.Errorf("%d: %q, očekivano %q", s.n, got, s.zeli)
		}
	}
	for n, zeli := range map[int]string{
		0: "listova", 1: "list", 2: "lista", 4: "lista", 5: "listova", 11: "listova", 12: "listova",
		14: "listova", 21: "list", 22: "lista", 25: "listova", 101: "list", 111: "listova", 112: "listova", 124: "lista",
	} {
		if got := UzBrojHR(n, "list", "lista", "listova"); got != zeli {
			t.Errorf("%d %s, očekivano %d %s", n, got, n, zeli)
		}
	}
}

// Rečenica o izostavljenim očitanjima slaže glagol i riječ s brojem, a
// broj koji je samo donja granica kaže „najmanje”.
func TestIzostavljenoKaoKvar(t *testing.T) {
	for n, zeli := range map[int]string{
		0:  "",
		1:  "Izostavljeno je 1 očitanje koje je kvar mjernog uređaja.",
		3:  "Izostavljena su 3 očitanja koja su kvar mjernog uređaja.",
		12: "Izostavljeno je 12 očitanja koja su kvar mjernog uređaja.",
		21: "Izostavljeno je 21 očitanje koje je kvar mjernog uređaja.",
	} {
		if d := IzostavljenoKaoKvar(n, false); d != zeli {
			t.Errorf("%d: %q, želim %q", n, d, zeli)
		}
	}
	if d := IzostavljenoKaoKvar(50, true); d != "Izostavljeno je najmanje 50 očitanja koja su kvar mjernog uređaja." {
		t.Errorf("donja granica: %q", d)
	}
}

// Rečenica o očitanjima koja čekaju ručno očitanje slaže glagol s brojem.
func TestIzostavljenoKaoCekanje(t *testing.T) {
	for n, zeli := range map[int]string{
		0:  "",
		1:  "Izostavljeno je 1 očitanje koje čeka ručno očitanje.",
		3:  "Izostavljena su 3 očitanja koja čekaju ručno očitanje.",
		12: "Izostavljeno je 12 očitanja koja čekaju ručno očitanje.",
	} {
		if d := IzostavljenoKaoCekanje(n, false); d != zeli {
			t.Errorf("%d: %q, želim %q", n, d, zeli)
		}
	}
	if d := IzostavljenoKaoCekanje(50, true); d != "Izostavljeno je najmanje 50 očitanja koja čekaju ručno očitanje." {
		t.Errorf("donja granica: %q", d)
	}
}
