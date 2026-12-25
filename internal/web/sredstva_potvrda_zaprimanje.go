package web

import (
	"slices"
	"strings"

	"gocop/internal/models"
	"gocop/internal/pdfw"
	"gocop/internal/xlsxw"
)

// Potvrda robe na putu ispisana poslije zaprimanja mora biti ista kao ona koja
// je potpisana pri slanju. Zato se slaže samo iz redaka slanja, a što je stiglo
// piše ispod potpisa, u zasebnom odlomku.

// naslovZaprimanja je naslov tog odlomka
const naslovZaprimanja = "Zaprimanje, upisano poslije slanja"

// odvojiZaprimanja dijeli retke zahvata na slanje i na zaprimanja, redom upisa.
// Zahvat koji ne ide na put nema zaprimanja.
func odvojiZaprimanja(redci []models.Promet) (slanje, zaprimanja []models.Promet) {
	if !slices.ContainsFunc(redci, models.Promet.IdeNaPut) {
		return redci, nil
	}
	for _, x := range redci {
		if x.IdeNaPut() {
			slanje = append(slanje, x)
		} else {
			zaprimanja = append(zaprimanja, x)
		}
	}
	for i := range zaprimanja { // napomenu „iz …” upisuje program kad je polje prazno (Zaprimi)
		if zaprimanja[i].Napomena == "iz "+slanje[0].SkladisteNaziv {
			zaprimanja[i].Napomena = ""
		}
	}
	slices.SortStableFunc(zaprimanja, func(a, b models.Promet) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return slanje, zaprimanja
}

// tekstZaprimanja je po redak za svako zaprimanje i otpisani manjak: koliko,
// kada i tko. Manjak je u knjizi upisan kao dolazak i otpis iste količine
// (OtpisiManjak), a ovdje je to jedan redak.
func tekstZaprimanja(zaprimanja []models.Promet) []string {
	var out []string
	for _, x := range zaprimanja {
		dolazakManjka := x.Kolicina > 0 && slices.ContainsFunc(zaprimanja, func(o models.Promet) bool {
			return o.Kolicina == -x.Kolicina && o.CreatedAt.Equal(x.CreatedAt)
		})
		if !dolazakManjka {
			out = append(out, redakZaprimanja(x))
		}
	}
	return out
}

// redakZaprimanja je jedno zaprimanje, ili manjak kad je količina manja od nule
func redakZaprimanja(x models.Promet) string {
	kolicina := kolicinaHR(absKolicina(x.Kolicina)) + " " + x.Jedinica
	dijelovi := []string{"zaprimljeno " + kolicina}
	polje := func(oznaka, tekst string) {
		if tekst = strings.TrimRight(strings.TrimSpace(tekst), "."); tekst != "" {
			dijelovi = append(dijelovi, oznaka+tekst)
		}
	}
	if x.Kolicina < 0 {
		dijelovi[0] = "nije stiglo " + kolicina
		polje("", x.Napomena) // „manjak pri prijevozu: razlog”
	} else {
		polje("preuzeo: ", x.Preuzeo)
		polje("dokument: ", x.Dokument)
		polje("napomena: ", x.Napomena)
	}
	polje("upisao: ", x.UserName+", "+x.CreatedAt.In(models.Zagreb).Format("02.01.2006. 15:04"))
	return x.Datum.Format("02.01.2006.") + ": " + strings.Join(dijelovi, "; ")
}

// zaprimanjaPDF crta odlomak o zaprimanju ispod potpisa; bez zaprimanja ništa
func zaprimanjaPDF(d *pdfw.Doc, zaprimanja []models.Promet) {
	redci := tekstZaprimanja(zaprimanja)
	if len(redci) == 0 {
		return
	}
	const podnozje = 14 // na dnu lista već piše podnožje potvrde
	d.Dolje += podnozje
	defer func() { d.Dolje -= podnozje }()
	d.Y += 18
	d.Osiguraj(40)
	d.Tekst(d.Lijevo, d.Y, 9, true, naslovZaprimanja)
	d.Y += 8
	for _, r := range redci {
		d.Osiguraj(24)
		d.OdlomakU(d.Lijevo, d.Sirina(), r, 8.5, false, pdfw.Lijevo)
		d.Y += 3
	}
}

// zaprimanjaLista dodaje isti odlomak na kraj Excela
func zaprimanjaLista(l *xlsxw.List, zaprimanja []models.Promet, stupaca int) {
	redci := tekstZaprimanja(zaprimanja)
	if len(redci) == 0 {
		return
	}
	l.Dodaj()
	for i, tekst := range append([]string{naslovZaprimanja}, redci...) {
		stil := xlsxw.TablicaTekst
		if i == 0 {
			stil = xlsxw.TablicaPod
		}
		r := l.Redak()
		red := make([]xlsxw.Celija, stupaca)
		for c := range red {
			red[c] = xlsxw.T("", stil)
		}
		red[0] = xlsxw.T(tekst, stil)
		l.Dodaj(red...)
		l.Spoji(0, r, stupaca-1, r)
		l.Visina(r, visinaTeksta(tekst, 100, 18, 0))
	}
}
