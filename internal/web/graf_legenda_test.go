package web

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// ispodGrafa je stranica letve od legende nadalje, s prognozom p.
func ispodGrafa(t *testing.T, p *PrognozaNiza) string {
	t.Helper()
	sVremenomGrafa(t, p.Izdano)
	html := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Ana Anić"}, GaugeName: "Primjerovo",
		Chart: crtajNizSPrognozom(nizOcitanja(p.Izdano, 24), "vodostaj", nil, nil, p)})
	_, ispod, ima := strings.Cut(html, `<div class="graf-legenda"`)
	if !ima || strings.Contains(ispod, `class="prognoza-crta"`) {
		t.Fatal("ispod grafa nema legende")
	}
	return ispod
}

var reUzorak = regexp.MustCompile(`(?s)graf-uzorak-(\w+)" (viewBox.*?</svg>)([^<]*)`)

// Legenda nabraja što je na grafu: izmjereno, prognoza i raspon s postotkom koji
// nosi prognoza, a mađarska i srpska samo kad su ucrtane. Uzorci tuđih isti su
// kao na gumbima.
func TestLegendaIspodGrafa(t *testing.T) {
	izdano := time.Date(2026, 12, 25, 13, 0, 0, 0, models.Zagreb)
	for ime, k := range map[string]struct {
		p    *PrognozaNiza
		udio int
		tude []string
	}{
		"bez tuđih": {nizPrognoze(izdano, 72), 57, nil},
		"s tuđima":  {saTudima(nizPrognoze(izdano, 72), 140, 120), 83, []string{"mađarska", "srpska"}},
	} {
		k.p.Udio = k.udio
		legenda, ostalo, _ := strings.Cut(ispodGrafa(t, k.p), "</div>")
		var natpisi []string
		for _, m := range reUzorak.FindAllStringSubmatch(legenda, -1) {
			natpisi = append(natpisi, m[3])
			if (m[1] == "hu" || m[1] == "rs") && !strings.Contains(ostalo, "graf-uzorak-"+m[1]+`" `+m[2]) {
				t.Errorf("%s: uzorak u legendi nije isti kao na gumbu: %s", ime, m[0])
			}
		}
		zeli := append([]string{"izmjereno", "prognoza", fmt.Sprintf("raspon %d %%", k.udio)}, k.tude...)
		if !slices.Equal(natpisi, zeli) {
			t.Errorf("%s: u legendi piše %q, želim %q", ime, natpisi, zeli)
		}
	}
}

// Redom ispod grafa stoje legenda, rečenica o izdanju i rasponu s upozorenjem,
// odabrani sat, gumbi i rečenica o dodiru. Svaka je samo jednom.
func TestRedoslijedIspodGrafa(t *testing.T) {
	p := saTudima(nizPrognoze(time.Date(2026, 12, 25, 13, 0, 0, 0, models.Zagreb), 72), 140, 120)
	p.Upitno = "Prognoza može biti manje točna najranije za 34 h"
	p.TudeNeProcitane = "Poruka o tuđoj prognozi."
	ispod, mjesto := ispodGrafa(t, p), -1
	for _, zeli := range []string{fmt.Sprintf("raspon %d %%", p.Udio),
		fmt.Sprintf("Prognoza izdana 25.12.2026. u 13:00. Očekuje se da vrijednost ostane unutar raspona u %d\u00a0%% slučajeva. Prognoza može biti manje točna najranije za 34 h.", p.Udio),
		`<p class="graf-sat">`, `class="graf-prognoze"`, "Dodir na naziv skriva crtu.", "Poruka o tuđoj prognozi."} {
		i := strings.Index(ispod, zeli)
		if i <= mjesto || strings.Count(ispod, zeli) != 1 {
			t.Errorf("%q nije na svom mjestu ili ga nema točno jednom", zeli)
		}
		mjesto = i
	}
}
