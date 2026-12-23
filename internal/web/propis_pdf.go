package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/pdfw"
	"gocop/internal/propisi"
	"gocop/internal/service"
)

// Veličine u PDF-u propisa
const (
	velicinaPropisa = 10.0 // tekst propisa
	uvlakaPropisa   = 16.0 // uvlaka točke po razini
)

// PDF je čistopis propisa u stanju koje je izabrano na stranici propisa
// (Odluke 8. 12. 2026.): isti izbor stanja, dana i promjena. Otvara se u
// pregledniku, a ime datoteke je adresa propisa i stanje.
func (h *PropisiHandler) PDF(w http.ResponseWriter, r *http.Request) {
	svc := h.servis(w)
	if svc == nil {
		return
	}
	st, err := svc.PropisUStanju(r.Context(), r.PathValue("propis"), izborStanja(r))
	if err != nil {
		h.greska(w, r, svc, err, "")
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+imeDatotekePropisa(st)+`"`)
	_, _ = w.Write(PDFPropisa(st, time.Now()))
}

// imeDatotekePropisa je „zakon-o-vodama-nn-47-23.pdf” za pročišćeni tekst
// do izmjene NN 47/23, a „…-izvorni.pdf” za izvorni tekst
func imeDatotekePropisa(st *service.StranicaPropisa) string {
	stanje := service.StanjeIzvorni
	if ps := st.Stanje; ps != nil && ps.Procisceno {
		stanje = strings.NewReplacer(" ", "-", "/", "-").Replace(strings.ToLower(ps.ZadnjaNN))
	}
	return st.Propis.Adresa + "-" + stanje + ".pdf"
}

// PDFPropisa crta propis na A4: zaglavlje s nazivom, izdanjem i stanjem,
// rečenicu o službenom tekstu, uz promjene legendu boja, pa sve dijelove
// redom. Podnožje svake stranice kaže kad je ispisano, bez imena osobe.
func PDFPropisa(st *service.StranicaPropisa, ispisano time.Time) []byte {
	p := st.Propis
	d := pdfw.Novi(p.Naziv, "goCOP")
	d.Predmet = "goCOP propis " + p.Adresa
	t := ispisano.In(models.Zagreb)
	kad := fmt.Sprintf("Ispisano iz goCOP-a %d. %d. %d. u %s", t.Day(), int(t.Month()), t.Year(), t.Format("15:04"))
	d.Podnozje = func(d *pdfw.Doc, stranica, ukupno int) {
		d.TekstSredina(d.W/2, d.H-d.Dolje+30, 7, false, fmt.Sprintf("%s · stranica %d od %d", kad, stranica, ukupno))
	}
	zaglavljePropisa(d, st)
	for _, dio := range st.Dijelovi {
		dioPropisaPDF(d, dio)
	}
	return d.Bajtovi()
}

// zaglavljePropisa je naziv, izdanje i stanje; uz pročišćeni tekst i
// rečenica o službenom tekstu, a uz promjene legenda boja
func zaglavljePropisa(d *pdfw.Doc, st *service.StranicaPropisa) {
	p := st.Propis
	d.Odlomak(p.Naziv, 15, true, pdfw.Lijevo)
	d.Razmak(4)
	d.Odlomak(p.Izdanje(), velicinaPropisa, false, pdfw.Lijevo)
	d.Odlomak(stanjeUPDF(st.Stanje), velicinaPropisa, false, pdfw.Lijevo)
	if ps := st.Stanje; ps != nil && ps.Procisceno {
		d.Razmak(4)
		sluzbeni := "onaj u Narodnim novinama"
		if !p.NN.UNN() {
			sluzbeni = "odobreni akt"
		}
		d.Odlomak("Pročišćeni tekst služi za snalaženje. Službeni tekst je "+sluzbeni+".", 9, false, pdfw.Lijevo)
		if len(ps.Legenda) > 0 {
			d.Razmak(4)
			d.OdlomakKomada(d.Lijevo, d.Sirina(), legendaUPDF(ps.Legenda), 9, pdfw.Lijevo)
		}
	}
	d.Razmak(6)
	d.Crta(d.Lijevo, d.Y, d.W-d.Desno, d.Y)
	d.Razmak(6)
}

// stanjeUPDF je „Pročišćeni tekst: NN 66/19, 84/21, vrijedi od 31. 7. 2021.”
// ili „Izvorni tekst”
func stanjeUPDF(ps *service.PrikazStanja) string {
	if ps == nil || !ps.Procisceno {
		return "Izvorni tekst"
	}
	s := "Pročišćeni tekst: " + ps.Odabrano.Natpis
	if ps.Odabrano.Od != "" {
		s += ", vrijedi od " + ps.Odabrano.Od
	}
	return s
}

// legendaUPDF je legenda boja kao na stranici (propisLegenda)
func legendaUPDF(legenda []service.BojaIzmjene) []pdfw.Komad {
	out := []pdfw.Komad{{Tekst: "Svaka izmjena ima svoju boju: "}}
	for _, b := range legenda {
		out = append(out, pdfw.Komad{Tekst: tvrdiRazmak(b.NN.Kratko()), Boja: pdfw.BojaIzmjene(b.Boja), Podebljano: true}, pdfw.Komad{Tekst: " "})
	}
	return append(out, pdfw.Komad{Tekst: "Izbrisano je prekriženo, a dodano podcrtano isprekidanom crtom."})
}

// tvrdiRazmak drži oznaku „NN 47/23” u jednom retku
func tvrdiRazmak(s string) string { return strings.ReplaceAll(s, " ", " ") }

// dioPropisaPDF crta jedan dio kao propisDio u propisi_dijelovi.html: brisan
// dio kao redak „Članak 98. (brisan NN …)”, dio s promjenama, cjelinu s
// naslovom ili dio sa stavcima
func dioPropisaPDF(d *pdfw.Doc, dio service.DioNaStranici) {
	switch {
	case dio.BrisanU != "" && dio.Promjene == nil:
		naslovDijelaPDF(d, dio.Naziv()+" ("+dio.BrisanU+")")
	case dio.Promjene != nil:
		promjeneDijelaPDF(d, dio)
	case dio.Cjelina():
		cjelinaPDF(d, dio)
	default:
		dioSaStavcimaPDF(d, dio)
	}
}

// cjelinaPDF je naslov glave, odjeljka, dijela Plana ili priloga
// („Glava I. OPĆE ODREDBE”), a ispod njega tekst, kad ga cjelina ima: prilog
// ima stavke i tablice kao članak
func cjelinaPDF(d *pdfw.Doc, dio service.DioNaStranici) {
	naziv := dio.Naziv()
	if dio.Broj != "" && dio.Naslov != "" {
		naziv += " " + dio.Naslov
	}
	d.Razmak(8)
	d.Osiguraj(48)
	d.Odlomak(naziv, 12, true, pdfw.Sredina)
	d.Razmak(4)
	for _, s := range dio.Stavci {
		stavakPDF(d, s, dio.Poveznica)
	}
}

// dioSaStavcimaPDF je članak, točka Plana, uvod, završetak ili odlomak:
// naslov iznad članka, naziv i stavci
func dioSaStavcimaPDF(d *pdfw.Doc, dio service.DioNaStranici) {
	if dio.Naslov != "" && dio.Vrsta == models.DioClanak {
		d.Razmak(6)
		d.Osiguraj(48)
		d.Odlomak(dio.Naslov, velicinaPropisa, true, pdfw.Sredina)
	}
	naziv := dio.Naziv()
	if dio.Neprepoznato {
		naziv = "Nije prepoznato"
	}
	naslovDijelaPDF(d, naziv)
	for _, s := range dio.Stavci {
		stavakPDF(d, s, dio.Poveznica)
	}
}

// naslovDijelaPDF je „Članak 12.” na sredini; ne ostaje sam na dnu stranice
func naslovDijelaPDF(d *pdfw.Doc, naziv string) {
	d.Razmak(6)
	d.Osiguraj(40)
	d.Odlomak(naziv, velicinaPropisa, true, pdfw.Sredina)
	d.Razmak(3)
}

// promjeneDijelaPDF crta dio s promjenama kao propisPromjene: izbrisano
// prekriženo, dodano isprekidano podcrtano, iza promjene oznaka izmjene.
// Prilog ima naslov cjeline: naziv i naslov priloga, s promjenama naslova.
func promjeneDijelaPDF(d *pdfw.Doc, dio service.DioNaStranici) {
	pr := dio.Promjene
	switch {
	case dio.Cjelina():
		naslovCjelineSPromjenamaPDF(d, dio.Naziv(), pr.Naslov)
	case pr.Naslov != nil && dio.Vrsta == models.DioClanak:
		d.Razmak(6)
		d.Osiguraj(48)
		d.OdlomakKomada(d.Lijevo, d.Sirina(), komadiUPDF(pr.Naslov.Komadi, true), velicinaPropisa, pdfw.Sredina)
		naslovDijelaPDF(d, dio.Naziv())
	default:
		naslovDijelaPDF(d, dio.Naziv())
	}
	if pr.Brisan != "" {
		d.OdlomakKomada(d.Lijevo, d.Sirina(), []pdfw.Komad{{Tekst: tvrdiRazmak(pr.Brisan), Boja: pdfw.BojaIzmjene(pr.Boja), Sitno: true}}, velicinaPropisa, pdfw.Lijevo)
	}
	for _, r := range pr.Retci {
		x := uvlakaPropisa * float64(r.Razina)
		d.OdlomakKomada(d.Lijevo+x, d.Sirina()-x, komadiUPDF(r.Komadi, false), velicinaPropisa, pdfw.Lijevo)
		d.Razmak(3)
	}
}

// naslovCjelineSPromjenamaPDF je naslov priloga kao u cjelinaPDF („Prilog I.
// POPIS …”), a naslov ima promjene u boji izmjene
func naslovCjelineSPromjenamaPDF(d *pdfw.Doc, naziv string, naslov *service.RedakPromjena) {
	komadi := []pdfw.Komad{{Tekst: naziv, Podebljano: true}}
	if naslov != nil {
		komadi = append(append(komadi, pdfw.Komad{Tekst: " ", Podebljano: true}), komadiUPDF(naslov.Komadi, true)...)
	}
	d.Razmak(8)
	d.Osiguraj(48)
	d.OdlomakKomada(d.Lijevo, d.Sirina(), komadi, 12, pdfw.Sredina)
	d.Razmak(4)
}

// komadiUPDF su komadi retka s promjenama (propisKomadi): boja izmjene,
// prekriženo ili podcrtano, a iza promjene sitna oznaka „NN 47/23”
func komadiUPDF(komadi []service.KomadPromjene, podebljano bool) []pdfw.Komad {
	var out []pdfw.Komad
	for _, k := range komadi {
		boja := pdfw.BojaIzmjene(k.Boja)
		out = append(out, pdfw.Komad{Tekst: k.Tekst, Boja: boja, Podebljano: podebljano,
			Prekrizeno: k.Vrsta == propisi.OdsjecakIzbrisan, Podcrtano: k.Vrsta == propisi.OdsjecakDodan})
		if k.Oznaka != "" {
			out = append(out, pdfw.Komad{Tekst: " "}, pdfw.Komad{Tekst: tvrdiRazmak(k.Oznaka), Boja: boja, Sitno: true}, pdfw.Komad{Tekst: " "})
		}
	}
	return out
}

// stavakPDF crta stavak kao propisStavak: oznaka i tekst, točke nabrajanja,
// tablica i rečenica iza nabrajanja. Tablica koja ne stane u širinu
// stranice ostaje na stranici propisa, a PDF kaže gdje.
func stavakPDF(d *pdfw.Doc, s models.StavakPropisa, poveznica string) {
	tekst := strings.TrimSpace(s.Oznaka + " " + s.Tekst)
	if tekst != "" {
		d.Odlomak(tekst, velicinaPropisa, false, pdfw.Lijevo)
		d.Razmak(3)
	}
	for _, t := range s.Tocke {
		tockaPDF(d, t, 1)
	}
	if s.Tablica != nil && len(s.Tablica.Retci) > 0 {
		d.Razmak(2)
		if !d.Tablica(d.Lijevo, d.Sirina(), celijePDF(s.Tablica), 8) {
			d.Odlomak("Tablica je na stranici propisa: "+poveznica, velicinaPropisa, false, pdfw.Lijevo)
		}
		d.Razmak(4)
	}
	if s.Nastavak != "" {
		d.Odlomak(s.Nastavak, velicinaPropisa, false, pdfw.Lijevo)
		d.Razmak(3)
	}
}

// tockaPDF crta točku nabrajanja uvučenu po razini, s točkama niže razine i
// rečenicom iza njihova nabrajanja
func tockaPDF(d *pdfw.Doc, t models.TockaPropisa, razina int) {
	x := uvlakaPropisa * float64(razina)
	tekst := t.Tekst
	if t.Vrsta == models.TockaPodstavak {
		tekst = "– " + tekst
	}
	d.OdlomakU(d.Lijevo+x, d.Sirina()-x, strings.TrimSpace(t.Oznaka+" "+tekst), velicinaPropisa, false, pdfw.Lijevo)
	d.Razmak(2)
	for _, n := range t.Tocke {
		tockaPDF(d, n, razina+1)
	}
	if t.Nastavak != "" {
		d.OdlomakU(d.Lijevo+x, d.Sirina()-x, t.Nastavak, velicinaPropisa, false, pdfw.Lijevo)
		d.Razmak(2)
	}
}

// celijePDF je tablica propisa za pdfw; prvi redak je zaglavlje, podebljan
// kao na stranici
func celijePDF(t *models.TablicaPropisa) [][]pdfw.Celija {
	out := make([][]pdfw.Celija, len(t.Retci))
	for i, red := range t.Retci {
		for _, c := range red {
			out[i] = append(out[i], pdfw.Celija{Tekst: c.Tekst, Redaka: c.Redaka, Stupaca: c.Stupaca, Podebljano: c.Podebljano || i == 0})
		}
	}
	return out
}
