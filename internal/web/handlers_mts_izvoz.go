package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/xlsxw"
)

// IzvoziTablicu piše popis sredstava sektora na dan kao .xlsx, u obliku
// koji sektori šalju Glavnom centru
func (h *MtsHandler) IzvoziTablicu(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if data.Sektor == "" {
		redirectWith(w, r, "/sredstva", "error", "Tablica za Glavni centar radi se po sektoru; odaberi sektor.")
		return
	}
	dan := time.Now().In(models.Zagreb)
	if t, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("dan"), models.Zagreb); err == nil {
		dan = t
	}
	t, err := h.svc().Tablica(r.Context(), data.Sektor, dan)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	terms := models.Terms()
	z := ZaglavljeIzvoza{Organizacija: terms.OrgName, Sektor: data.Sektor, Datum: time.Now().In(models.Zagreb)}
	if terms.HasLogo() && terms.LogoMime == "image/png" {
		z.LogoPNG = terms.Logo
	}
	nazivSektora := terms.Sector + " " + data.Sektor
	for _, sk := range data.Sektori {
		if sk.ID == data.Sektor {
			z.Odjel, z.Centar, nazivSektora = sk.VgoName, sk.CenterCop, sk.Name
			z.Mjesto = strings.TrimSpace(strings.TrimPrefix(sk.CenterCop, terms.CenterShort))
		}
	}
	posaljiXLSX(w, "MTS_"+strings.ToLower(data.Sektor)+"_"+dan.Format("2006-01-02")+".xlsx", KnjigaMts(t, nazivSektora, z))
}

// IzvoziInventuru piše inventuru kao .xlsx, s usporedbom prema prethodnoj
// zaključenoj inventuri istog skladišta, za analizu iz godine u godinu
func (h *MtsHandler) IzvoziInventuru(w http.ResponseWriter, r *http.Request) {
	data := h.sektorskoPodaci(r)
	p, ok := h.ucitajPopis(w, r, &data)
	if !ok {
		return
	}
	sk := data.Skladiste
	// prethodna zaključena inventura istog skladišta
	var prosla *models.Popis
	if sve, err := h.svc().Popisi(r.Context(), "", sk.ID, 0); err == nil {
		for i := range sve {
			if sve[i].Dan.Before(p.Dan) && sve[i].Zakljucen() {
				if prosla == nil || sve[i].Dan.After(prosla.Dan) {
					x := sve[i]
					prosla = &x
				}
			}
		}
	}
	terms := models.Terms()
	z := ZaglavljeIzvoza{Organizacija: terms.OrgName, Sektor: sk.Sektor, Datum: time.Now().In(models.Zagreb)}
	if terms.HasLogo() && terms.LogoMime == "image/png" {
		z.LogoPNG = terms.Logo
	}
	for _, x := range data.Sektori {
		if x.ID == sk.Sektor {
			z.Odjel, z.Centar = x.VgoName, x.CenterCop
			z.Mjesto = strings.TrimSpace(strings.TrimPrefix(x.CenterCop, terms.CenterShort))
		}
	}
	posaljiXLSX(w, "inventura_"+models.OznakaSredstva(sk.Naziv)+"_"+p.Dan.Format("2006-01-02")+".xlsx", KnjigaInventure(p, sk, prosla, z))
}

// sektorskoPodaci je pageData; ime je ostalo od zajedničkog obrasca
func (h *MtsHandler) sektorskoPodaci(r *http.Request) MtsPageData { return h.pageData(r) }

// KnjigaInventure slaže inventuru na A4 vodoravno: redak po vrsti i obliku
// s knjižnim, prebrojanim, razlikom i potrebama, a uz to prebrojano na
// prethodnoj inventuri i razlika prema njemu
func KnjigaInventure(p *models.Popis, sk *models.Skladiste, prosla *models.Popis, z ZaglavljeIzvoza) *xlsxw.Knjiga {
	k := &xlsxw.Knjiga{LogoPNG: z.LogoPNG}
	B := xlsxw.T
	const stupaca = 10
	l := k.NoviList("Inventura")
	l.Vodoravno = true
	l.Sirine = []float64{6, 32, 7, 11, 11, 11, 11, 13, 13, 32}
	podnaslov := sk.Naziv
	if sk.AreaName != "" {
		podnaslov = fmt.Sprintf("BP %d %s · %s", sk.AreaID, sk.AreaName, sk.Naziv)
	}
	stanje := "nacrt"
	if p.Zakljucen() {
		stanje = "zaključena " + p.ZakljucenoAt.Format("02.01.2006.")
	}
	podnaslov += " · " + stanje
	if prosla != nil {
		podnaslov += " · usporedba s inventurom na dan " + prosla.Dan.Format("02.01.2006.")
	}
	zaglavljeLista(l, z, "INVENTURA SREDSTAVA ZA OBRANU OD POPLAVA NA DAN "+p.Dan.Format("02.01.2006."), podnaslov, stupaca)
	r := l.Redak()
	proslaOznaka := "Prethodna inventura"
	if prosla != nil {
		proslaOznaka += " " + prosla.Dan.Format("02.01.2006.")
	}
	l.Dodaj(B("R. br.", xlsxw.Zaglavlje), B("Vrsta sredstava", xlsxw.Zaglavlje), B("Jed.", xlsxw.Zaglavlje), B("Oblik", xlsxw.Zaglavlje), B("Knjižno", xlsxw.Zaglavlje),
		B("Prebrojano", xlsxw.Zaglavlje), B("Razlika", xlsxw.Zaglavlje), B(proslaOznaka, xlsxw.Zaglavlje), B("Promjena prema prethodnoj", xlsxw.Zaglavlje), B("Napomena", xlsxw.Zaglavlje))
	l.Visina(r, 32)
	l.PonoviRetke(r, r)
	broj := func(v float64, stil int) xlsxw.Celija {
		if v == 0 {
			return B("", stil)
		}
		return xlsxw.N(v, stil)
	}
	proslo := prebrojanoPrije(p, prosla)
	var zbrojRazlika int
	for _, g := range models.GrupeSredstava {
		red := make([]xlsxw.Celija, stupaca)
		for c := range red {
			red[c] = B("", xlsxw.TablicaPod)
		}
		red[0], red[1] = B(g.Rimski, xlsxw.TablicaPod), B(g.Naziv, xlsxw.TablicaPod)
		l.Dodaj(red...)
		n := 0
		for _, st := range p.Stavke {
			if st.Grupa != g.ID {
				continue
			}
			// svaki oblik je svoj redak; redni broj nosi samo prvi redak vrste
			rb := ""
			if st.Oblik == models.OblikOsnovni || st.Oblik == models.OblikPrazno {
				n++
				rb = strconv.Itoa(n) + "."
			}
			oblik := ""
			if st.Oblik != "" {
				oblik = models.OblikNaziv(st.Oblik)
			}
			razlika := st.Razlika()
			if razlika != 0 {
				zbrojRazlika++
			}
			var prije, promjena xlsxw.Celija = B("", xlsxw.TablicaBroj), B("", xlsxw.TablicaBroj)
			if prosla != nil {
				pr := proslo[st.VrstaID+"|"+st.Oblik]
				prije = broj(pr, xlsxw.TablicaBroj)
				promjena = broj(st.Utvrdjeno-pr, xlsxw.TablicaBroj)
			}
			l.Dodaj(B(rb, xlsxw.TablicaSredina), B(st.VrstaNaziv, xlsxw.Tablica), B(st.Jedinica, xlsxw.TablicaSredina), B(oblik, xlsxw.TablicaSredina),
				broj(st.Knjizno, xlsxw.TablicaBroj), broj(st.Utvrdjeno, xlsxw.TablicaBrojPod), broj(razlika, xlsxw.TablicaBroj), prije, promjena,
				B(napomenaStavke(st), xlsxw.TablicaTekst))
		}
	}
	napomenaLista(l, fmt.Sprintf("Knjižno je stanje iz prometa na dan inventure; razlika je prebrojano manje knjižno i zaključenjem se proknjižava kao usklađenje. Redaka s razlikom: %d. Izradio: %s, %s.%s Potrebe za nabavom vode se odvojeno, po godini. Iz programa goCOP.",
		zbrojRazlika, p.Izradio, p.IzradenoAt.Format("02.01.2006. 15:04"), naznaka(p.Napomena)), stupaca, 36)
	zp := z
	zp.Datum = p.Dan
	potpisiLista(l, zp, stupaca, []PotpisnikIzvoza{{Funkcija: "popis izvršio (skladištar)", Ime: p.Izradio}, {Funkcija: "član povjerenstva"}, {Funkcija: "rukovoditelj branjenog područja"}})
	return k
}

// naznaka je napomena inventure kao rečenica na dnu izvoza. Napomena koja
// završava točkom (i rečenica o otključavanju) ne dobiva drugu.
func naznaka(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return " Napomena: " + models.ZavrsenaRecenica(s)
}

// skladisteZahvata je skladište iz kojeg je zahvat: redak sa skladištem, kod
// izdavanja onaj negativni; povrat na putu ima samo redak s terena, pa je to
// odredište. Skladište koje se ne da pročitati potvrda izostavi.
func (h *MtsHandler) skladisteZahvata(r *http.Request, redci []models.Promet) *models.Skladiste {
	var sk *models.Skladiste
	for _, x := range redci {
		id := x.SkladisteID
		if id == "" && x.IdeNaPut() {
			id = x.PremaSkladisteID
		}
		if id != "" && (sk == nil || x.Kolicina < 0) {
			sk, _ = h.svc().Skladiste(r.Context(), id) // bez skladišta potvrda nema zaglavlja sektora, ali se ispiše
		}
	}
	return sk
}

// potvrdaZahvata je ono što stoji na potvrdi jednog zahvata, isto u Excelu i
// u PDF-u
type potvrdaZahvata struct {
	redci []models.Promet
	// zaprimanja su dolasci i otpisi manjka robe na putu, redom upisa. Nastali
	// su poslije potvrde, pa ne ulaze u ono što je na njoj potpisano.
	zaprimanja []models.Promet
	sk         *models.Skladiste
	sek        *models.Sector
	obrana     string
	z          ZaglavljeIzvoza
}

// ucitajPotvrdu čita retke zahvata, skladište, sektor i obranu; zahvat koji
// ne postoji javlja kao nepostojeću stranicu
func (h *MtsHandler) ucitajPotvrdu(w http.ResponseWriter, r *http.Request) (*potvrdaZahvata, bool) {
	data := h.pageData(r)
	redci, err := h.svc().PrometPotvrde(r.Context(), r.PathValue("veza"))
	if err != nil {
		posaljiGreskuIzvoza(w, "sredstva", "Potvrda zahvata sada se ne da izraditi", err)
		return nil, false
	}
	if len(redci) == 0 {
		http.NotFound(w, r)
		return nil, false
	}
	redci, zaprimanja := odvojiZaprimanja(redci)
	p := &potvrdaZahvata{redci: redci, zaprimanja: zaprimanja, sk: h.skladisteZahvata(r, redci), obrana: h.obranaZahvata(r, redci[0])}
	p.z, p.sek = zaglavljePotvrde(p.sk, data.Sektori)
	return p, true
}

// zaglavljePotvrde je zaglavlje potvrde i sektor skladišta iz kojeg je
// zahvat; bez skladišta potvrda nosi samo organizaciju
func zaglavljePotvrde(sk *models.Skladiste, sektori []models.Sector) (ZaglavljeIzvoza, *models.Sector) {
	terms := models.Terms()
	z := ZaglavljeIzvoza{Organizacija: terms.OrgName, Datum: time.Now().In(models.Zagreb)}
	if terms.HasLogo() && terms.LogoMime == "image/png" {
		z.LogoPNG = terms.Logo
	}
	if sk == nil {
		return z, nil
	}
	z.Sektor = sk.Sektor
	for i, x := range sektori {
		if x.ID == sk.Sektor {
			z.Odjel, z.Centar = x.VgoName, x.CenterCop
			z.Mjesto = strings.TrimSpace(strings.TrimPrefix(x.CenterCop, terms.CenterShort))
			return z, &sektori[i]
		}
	}
	return z, nil
}

// obranaZahvata je naziv obrane uz koju je zahvat upisan, prazno bez nje
func (h *MtsHandler) obranaZahvata(r *http.Request, prvi models.Promet) string {
	if h.journals == nil || prvi.JournalID == "" {
		return ""
	}
	if j, err := h.journals.GetJournal(r.Context(), prvi.JournalID); err == nil && j != nil {
		return j.DisplayTitle()
	}
	return ""
}

// imeDatoteke je ime potvrde: vrsta dokumenta, dan i početak oznake zahvata
func (p *potvrdaZahvata) imeDatoteke(nastavak string) string {
	prvi := p.redci[0]
	return models.OznakaSredstva(nazivPotvrde(prvi.Vrsta)) + "_" + prvi.Datum.Format("2006-01-02") + "_" + prvi.VezaID[:8] + nastavak
}

// IzvoziPotvrdu piše potvrdu jednog zahvata kao .xlsx: otpremnicu za
// izdavanje i prijenos, primku za primljeno, povratnicu za povrat, potvrdu
// za ostalo
func (h *MtsHandler) IzvoziPotvrdu(w http.ResponseWriter, r *http.Request) {
	p, ok := h.ucitajPotvrdu(w, r)
	if !ok {
		return
	}
	posaljiXLSX(w, p.imeDatoteke(".xlsx"), KnjigaPotvrde(p))
}

// IzvoziPotvrduPDF daje istu potvrdu kao PDF za ispis i vlastoručne potpise
// (Odluke 16. 11. 2026., 9)
func (h *MtsHandler) IzvoziPotvrduPDF(w http.ResponseWriter, r *http.Request) {
	p, ok := h.ucitajPotvrdu(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+p.imeDatoteke(".pdf")+`"`)
	_, _ = w.Write(pdfPotvrde(p, models.Terms()))
}

// nazivPotvrde je naslov dokumenta po vrsti zahvata
func nazivPotvrde(vrsta string) string {
	switch vrsta {
	case models.PrometIzdano, models.PrometPrijenos:
		return "Otpremnica"
	case models.PrometPrimka, models.PrometPocetno:
		return "Primka"
	case models.PrometPovrat:
		return "Povratnica"
	}
	return "Potvrda o zahvatu"
}

// brojPotvrde je broj dokumenta upisan uz zahvat, a bez njega početak oznake
// zahvata
func brojPotvrde(prvi models.Promet) string {
	if prvi.Dokument != "" {
		return prvi.Dokument
	}
	return strings.ToUpper(prvi.VezaID[:8])
}

// poljaPotvrde su retci iznad stavki, oznaka pa tekst; prazni se izostavljaju
func poljaPotvrde(redci []models.Promet, sk *models.Skladiste, obrana string) [][2]string {
	prvi := redci[0]
	var out [][2]string
	polje := func(oznaka, tekst string) {
		if strings.TrimSpace(tekst) != "" {
			out = append(out, [2]string{oznaka, tekst})
		}
	}
	if sk != nil {
		odakle := sk.Naziv
		if sk.AreaName != "" {
			odakle = fmt.Sprintf("BP %d %s · %s", sk.AreaID, sk.AreaName, sk.Naziv)
		}
		if sk.Adresa != "" {
			odakle += ", " + sk.Adresa
		}
		switch prvi.Vrsta {
		case models.PrometPrimka, models.PrometPocetno, models.PrometPovrat:
			polje("Skladište (prima)", odakle)
		default:
			polje("Skladište (izdaje)", odakle)
		}
	}
	polje(drugoMjestoPotvrde(redci, sk))
	polje("Obrana", obrana)
	polje("Naložio", prvi.Nalozio)
	polje(models.StranaOznaka(prvi.Vrsta), prvi.Preuzeo)
	polje("Napomena", prvi.Napomena)
	return out
}

// stavkePotvrde su retci zahvata bez ponavljanja: dvoredni potez (iz jednog
// mjesta u drugo) je jedna stavka
func stavkePotvrde(redci []models.Promet) []models.Promet {
	var out []models.Promet
	vidjeno := map[string]bool{}
	for _, x := range redci {
		kljuc := x.VrstaID + "|" + x.Oblik + "|" + kolicinaHR(absKolicina(x.Kolicina))
		if !vidjeno[kljuc] {
			vidjeno[kljuc] = true
			out = append(out, x)
		}
	}
	return out
}

// oblikStavke je naziv oblika stavke, prazno kad ga vrsta nema
func oblikStavke(x models.Promet) string {
	if x.Oblik == "" {
		return ""
	}
	return models.OblikNaziv(x.Oblik)
}

// upisaoPotvrde je redak o tome tko je zahvat upisao u program i kada
func upisaoPotvrde(prvi models.Promet) string {
	return "Upisao u program: " + prvi.UserName + ", " + prvi.CreatedAt.In(models.Zagreb).Format("02.01.2006. 15:04")
}

// potpisniciPotvrde su oni koji potpisuju potvrdu: skladištar, druga strana
// kad je ima, i tko je naložio
func potpisniciPotvrde(prvi models.Promet) []PotpisnikIzvoza {
	potpisnici := []PotpisnikIzvoza{{Funkcija: "izdao / zaprimio (skladištar)", Ime: prvi.UserName}}
	switch prvi.Vrsta {
	case models.PrometIzdano, models.PrometPrijenos, models.PrometPovrat, models.PrometPrimka:
		potpisnici = append(potpisnici, PotpisnikIzvoza{Funkcija: models.StranaOznaka(prvi.Vrsta), Ime: prvi.Preuzeo})
	}
	if prvi.Nalozio != "" {
		potpisnici = append(potpisnici, PotpisnikIzvoza{Funkcija: "naložio", Ime: prvi.Nalozio})
	}
	return potpisnici
}

// KnjigaPotvrde slaže potvrdu zahvata na A4 uspravno: broj i datum, odakle
// i kamo, stavke, tko je naložio, tko preuzeo i tko upisao, s potpisima
func KnjigaPotvrde(p *potvrdaZahvata) *xlsxw.Knjiga {
	redci, z := p.redci, p.z
	k := &xlsxw.Knjiga{LogoPNG: z.LogoPNG}
	B := xlsxw.T
	const stupaca = 8
	prvi := redci[0]
	l := k.NoviList(nazivPotvrde(prvi.Vrsta))
	l.Uspravno = true
	l.Sirine = []float64{7, 30, 12, 8, 12, 12, 12, 14}
	zaglavljeLista(l, z, strings.ToUpper(nazivPotvrde(prvi.Vrsta))+" br. "+brojPotvrde(prvi), models.PrometNaziv(prvi.Vrsta)+" · "+prvi.Datum.Format("02.01.2006."), stupaca)

	for _, p := range poljaPotvrde(redci, p.sk, p.obrana) {
		r := l.Redak()
		red := make([]xlsxw.Celija, stupaca)
		for c := range red {
			red[c] = B("", xlsxw.Tablica)
		}
		red[0], red[2] = B(p[0], xlsxw.TablicaPod), B(p[1], xlsxw.TablicaTekst)
		l.Dodaj(red...)
		l.Spoji(0, r, 1, r)
		l.Spoji(2, r, stupaca-1, r)
		l.Visina(r, visinaTeksta(p[1], 70, 18, 0))
	}

	l.Dodaj()
	r := l.Redak()
	l.Dodaj(B("R. br.", xlsxw.Zaglavlje), B("Vrsta sredstva", xlsxw.Zaglavlje), B("Oblik", xlsxw.Zaglavlje), B("Jed.", xlsxw.Zaglavlje), B("Količina", xlsxw.Zaglavlje),
		B("", xlsxw.Zaglavlje), B("", xlsxw.Zaglavlje), B("", xlsxw.Zaglavlje))
	l.Spoji(4, r, 7, r)
	l.Visina(r, 22)
	for i, x := range stavkePotvrde(redci) {
		rr := l.Redak()
		l.Dodaj(B(strconv.Itoa(i+1)+".", xlsxw.TablicaSredina), B(x.VrstaNaziv, xlsxw.Tablica), B(oblikStavke(x), xlsxw.TablicaSredina), B(x.Jedinica, xlsxw.TablicaSredina),
			xlsxw.N(absKolicina(x.Kolicina), xlsxw.TablicaBrojPod), B("", xlsxw.TablicaBrojPod), B("", xlsxw.TablicaBrojPod), B("", xlsxw.TablicaBrojPod))
		l.Spoji(4, rr, 7, rr)
		l.Visina(rr, 20)
	}
	l.Dodaj()
	rr := l.Redak()
	red := make([]xlsxw.Celija, stupaca)
	red[0] = B(upisaoPotvrde(prvi), xlsxw.Napomena)
	l.Dodaj(red...)
	l.Spoji(0, rr, stupaca-1, rr)
	zp := z
	zp.Datum = prvi.Datum
	potpisiLista(l, zp, stupaca, potpisniciPotvrde(prvi))
	zaprimanjaLista(l, p.zaprimanja, stupaca)
	return k
}

func absKolicina(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// IzvoziSkladiste piše karticu skladišta kao .xlsx: stanje na dan po
// vrstama s oblicima, potrebe iz inventure, i knjigu prometa na drugom listu
func (h *MtsHandler) IzvoziSkladiste(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	sk, ok := h.ucitajSkladiste(w, r, &data)
	if !ok {
		return
	}
	dan := time.Now().In(models.Zagreb)
	if t, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("dan"), models.Zagreb); err == nil {
		dan = t
	}
	stanje, err := h.svc().StanjeSkladista(r.Context(), sk.ID, &dan)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	potrebe := map[string]float64{}
	if pp, err := h.svc().PotrebeSkladista(r.Context(), sk.ID, models.GodinaPotreba(dan)); err == nil {
		for vrsta, x := range pp {
			potrebe[vrsta] = x.Kolicina
		}
	}
	promet, _ := h.svc().Promet(r.Context(), repository.FiltarPrometa{SkladisteID: sk.ID, Do: &dan})
	terms := models.Terms()
	z := ZaglavljeIzvoza{Organizacija: terms.OrgName, Sektor: sk.Sektor, Datum: time.Now().In(models.Zagreb)}
	if terms.HasLogo() && terms.LogoMime == "image/png" {
		z.LogoPNG = terms.Logo
	}
	for _, x := range data.Sektori {
		if x.ID == sk.Sektor {
			z.Odjel, z.Centar = x.VgoName, x.CenterCop
			z.Mjesto = strings.TrimSpace(strings.TrimPrefix(x.CenterCop, terms.CenterShort))
		}
	}
	posaljiXLSX(w, "MTS_"+models.OznakaSredstva(sk.Naziv)+"_"+dan.Format("2006-01-02")+".xlsx", KnjigaSkladista(sk, dan, stanje, potrebe, promet, z))
}

func imaNeispravnog(stanje []models.StanjeVrste) bool {
	for _, sv := range stanje {
		if sv.Oblik(models.OblikNeispravno) != 0 {
			return true
		}
	}
	return false
}

func glavaStanjaSkladista(dan time.Time, neispravno bool) ([]float64, []xlsxw.Celija) {
	B := xlsxw.T
	potrebaNaslov := fmt.Sprintf("Potrebe za nabavom u %d.", models.GodinaPotreba(dan))
	if neispravno {
		return []float64{6, 30, 7, 12, 11, 11, 11, 12, 20}, []xlsxw.Celija{
			B("R. br.", xlsxw.Zaglavlje), B("Vrsta sredstava", xlsxw.Zaglavlje), B("Jed.", xlsxw.Zaglavlje), B("Stanje na dan", xlsxw.Zaglavlje),
			B("od toga prazno", xlsxw.Zaglavlje), B("od toga napunjeno", xlsxw.Zaglavlje), B("od toga neispravno", xlsxw.Zaglavlje),
			B(potrebaNaslov, xlsxw.Zaglavlje), B("Napomena", xlsxw.Zaglavlje),
		}
	}
	return []float64{6, 34, 7, 12, 12, 12, 12, 24}, []xlsxw.Celija{
		B("R. br.", xlsxw.Zaglavlje), B("Vrsta sredstava", xlsxw.Zaglavlje), B("Jed.", xlsxw.Zaglavlje), B("Stanje na dan", xlsxw.Zaglavlje),
		B("od toga prazno", xlsxw.Zaglavlje), B("od toga napunjeno", xlsxw.Zaglavlje),
		B(potrebaNaslov, xlsxw.Zaglavlje), B("Napomena", xlsxw.Zaglavlje),
	}
}

func celijaBroj(v float64, stil int) xlsxw.Celija {
	if v == 0 {
		return xlsxw.T("", stil)
	}
	return xlsxw.N(v, stil)
}

func redakStanjaSkladista(sv models.StanjeVrste, potreba float64, neispravno bool) []xlsxw.Celija {
	B := xlsxw.T
	prazno, napunjeno := B("", xlsxw.TablicaBroj), B("", xlsxw.TablicaBroj)
	if sv.Vrsta.ImaOblike() {
		prazno = celijaBroj(sv.Oblik(models.OblikPrazno), xlsxw.TablicaBroj)
		napunjeno = celijaBroj(sv.Oblik(models.OblikPunjeno), xlsxw.TablicaBroj)
	}
	red := []xlsxw.Celija{
		B(strconv.Itoa(sv.Vrsta.Redoslijed)+".", xlsxw.TablicaSredina), B(sv.Vrsta.Naziv, xlsxw.Tablica), B(sv.Vrsta.Jedinica, xlsxw.TablicaSredina),
		celijaBroj(sv.Ukupno, xlsxw.TablicaBrojPod), prazno, napunjeno,
	}
	if neispravno {
		red = append(red, celijaBroj(sv.Oblik(models.OblikNeispravno), xlsxw.TablicaBroj))
	}
	return append(red, celijaBroj(potreba, xlsxw.TablicaBroj), B("", xlsxw.Tablica))
}

// KnjigaSkladista slaže karticu jednog skladišta: list stanja na dan (redak
// po vrsti, oblici u zasebnim stupcima, potrebe iz inventure) i list prometa
func KnjigaSkladista(sk *models.Skladiste, dan time.Time, stanje []models.StanjeVrste, potrebe map[string]float64, promet []models.Promet, z ZaglavljeIzvoza) *xlsxw.Knjiga {
	k := &xlsxw.Knjiga{LogoPNG: z.LogoPNG}
	B := xlsxw.T
	neispravno := imaNeispravnog(stanje)
	sirine, glava := glavaStanjaSkladista(dan, neispravno)
	stupaca := len(glava)
	l := k.NoviList("Stanje")
	l.Uspravno = true
	l.Sirine = sirine
	podnaslov := sk.Naziv
	if sk.AreaName != "" {
		podnaslov = fmt.Sprintf("BP %d %s · %s", sk.AreaID, sk.AreaName, sk.Naziv)
	}
	if sk.Adresa != "" {
		podnaslov += " · " + sk.Adresa
	}
	zaglavljeLista(l, z, "STANJE SREDSTAVA ZA OBRANU OD POPLAVA NA DAN "+dan.Format("02.01.2006."), podnaslov, stupaca)
	r := l.Redak()
	l.Dodaj(glava...)
	l.Visina(r, 30)
	l.PonoviRetke(r, r)
	for _, g := range models.GrupeSredstava {
		red := make([]xlsxw.Celija, stupaca)
		for c := range red {
			red[c] = B("", xlsxw.TablicaPod)
		}
		red[0], red[1] = B(g.Rimski, xlsxw.TablicaPod), B(g.Naziv, xlsxw.TablicaPod)
		l.Dodaj(red...)
		for _, sv := range stanje {
			if sv.Vrsta.Grupa != g.ID {
				continue
			}
			l.Dodaj(redakStanjaSkladista(sv, potrebe[sv.Vrsta.ID], neispravno)...)
		}
	}
	napomenaLista(l, "Stanje je zbroj prometa do toga dana. Potrebe za nabavom su iz evidencije potreba za godinu nabave. Iz programa goCOP.", stupaca, 24)
	potpisiLista(l, z, stupaca, []PotpisnikIzvoza{{Funkcija: "skladištar"}, {Funkcija: "rukovoditelj branjenog područja"}})

	listPrometa(k, "KNJIGA PROMETA SREDSTAVA — "+sk.Naziv, "do "+dan.Format("02.01.2006.")+", najnoviji prvi", promet, z, false)
	return k
}

// listPrometa dodaje knjizi list s knjigom prometa: redak po retku, s
// mjestom, nalogom, preuzimateljem, dokumentom i onim tko je upisao
func listPrometa(k *xlsxw.Knjiga, naslov, podnaslov string, promet []models.Promet, z ZaglavljeIzvoza, saSkladistem bool) {
	B := xlsxw.T
	p := k.NoviList("Promet")
	p.Vodoravno = true
	stupaca := 12
	if saSkladistem {
		stupaca = 13
	}
	p.Sirine = []float64{11, 18, 30, 11, 11, 8, 30, 20, 20, 18, 18, 30}
	if saSkladistem {
		p.Sirine = append([]float64{11, 18, 24}, p.Sirine[2:]...)
	}
	zaglavljeLista(p, z, naslov, podnaslov, stupaca)
	r := p.Redak()
	glava := []xlsxw.Celija{B("Datum", xlsxw.Zaglavlje), B("Zahvat", xlsxw.Zaglavlje)}
	if saSkladistem {
		glava = append(glava, B("Skladište", xlsxw.Zaglavlje))
	}
	glava = append(glava, B("Sredstvo", xlsxw.Zaglavlje), B("Oblik", xlsxw.Zaglavlje), B("Količina", xlsxw.Zaglavlje), B("Jed.", xlsxw.Zaglavlje),
		B("Mjesto (teren / drugo skladište)", xlsxw.Zaglavlje), B("Naložio", xlsxw.Zaglavlje), B("Preuzeo / dopremio", xlsxw.Zaglavlje), B("Dokument", xlsxw.Zaglavlje), B("Upisao", xlsxw.Zaglavlje), B("Napomena", xlsxw.Zaglavlje))
	p.Dodaj(glava...)
	p.Visina(r, 30)
	p.PonoviRetke(r, r)
	for _, x := range promet {
		mjesto := ""
		if x.SkladisteID == "" {
			mjesto = x.MjestoNaziv()
		}
		red := []xlsxw.Celija{B(x.Datum.Format("02.01.2006."), xlsxw.TablicaSredina), B(models.PrometNaziv(x.Vrsta), xlsxw.Tablica)}
		if saSkladistem {
			red = append(red, B(x.SkladisteNaziv, xlsxw.Tablica))
		}
		red = append(red, B(x.VrstaNaziv, xlsxw.Tablica), B(models.OblikNaziv(x.Oblik), xlsxw.TablicaSredina), xlsxw.N(x.Kolicina, xlsxw.TablicaBroj), B(x.Jedinica, xlsxw.TablicaSredina),
			B(mjesto, xlsxw.TablicaTekst), B(x.Nalozio, xlsxw.TablicaTekst), B(x.Preuzeo, xlsxw.TablicaTekst), B(x.Dokument, xlsxw.Tablica), B(x.UserName, xlsxw.Tablica), B(x.Napomena, xlsxw.TablicaTekst))
		p.Dodaj(red...)
	}
	napomenaLista(p, "Količina sa znakom: u mjesto pozitivno, iz mjesta negativno. Redci istog poteza (izdavanje, prijenos, punjenje) idu u paru. Iz programa goCOP.", stupaca, 24)
}

// filtarIzvozaKnjige su filtri Excela knjige iz adrese, s opisom za zaglavlje
func filtarIzvozaKnjige(q url.Values, sektor string) (repository.FiltarPrometa, []string) {
	fl := repository.FiltarPrometa{Sektor: sektor, SkladisteID: q.Get("skladiste"), VrstaID: q.Get("vrsta"), Zahvat: zahvatKnjige(q.Get("zahvat"))}
	var opis []string
	if fl.Zahvat != "" {
		opis = append(opis, models.PrometNaziv(fl.Zahvat))
	}
	if t, err := time.ParseInLocation("2006-01-02", q.Get("od"), models.Zagreb); err == nil {
		fl.Od = &t
		opis = append(opis, "od "+t.Format("02.01.2006."))
	}
	if t, err := time.ParseInLocation("2006-01-02", q.Get("do"), models.Zagreb); err == nil {
		fl.Do = &t
		opis = append(opis, "do "+t.Format("02.01.2006."))
	}
	return fl, opis
}

// IzvoziPromet piše knjigu prometa po istim filtrima kao stranica
func (h *MtsHandler) IzvoziPromet(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	q := r.URL.Query()
	fl, opis := filtarIzvozaKnjige(q, data.Sektor)
	naslov := "KNJIGA PROMETA SREDSTAVA"
	if fl.SkladisteID != "" {
		if sk, _ := h.svc().Skladiste(r.Context(), fl.SkladisteID); sk != nil {
			naslov += " — " + sk.Naziv
		}
	} else if data.Sektor != "" {
		naslov += " — " + models.Terms().Sector + " " + data.Sektor
	}
	if fl.VrstaID != "" {
		if v, _ := h.svc().Vrsta(r.Context(), fl.VrstaID); v != nil {
			opis = append(opis, v.Naziv)
		}
	}
	promet, err := h.svc().Promet(r.Context(), fl)
	if err != nil {
		posaljiGreskuIzvoza(w, "sredstva", "Knjiga prometa sada se ne da izvesti", err)
		return
	}
	terms := models.Terms()
	z := ZaglavljeIzvoza{Organizacija: terms.OrgName, Sektor: data.Sektor, Datum: time.Now().In(models.Zagreb)}
	if terms.HasLogo() && terms.LogoMime == "image/png" {
		z.LogoPNG = terms.Logo
	}
	for _, x := range data.Sektori {
		if x.ID == data.Sektor {
			z.Odjel, z.Centar = x.VgoName, x.CenterCop
		}
	}
	k := &xlsxw.Knjiga{LogoPNG: z.LogoPNG}
	podnaslov := strings.Join(opis, " · ")
	if podnaslov == "" {
		podnaslov = "sav promet, najnoviji prvi"
	}
	listPrometa(k, naslov, podnaslov, promet, z, fl.SkladisteID == "")
	posaljiXLSX(w, "MTS_promet_"+time.Now().In(models.Zagreb).Format("2006-01-02")+".xlsx", k)
}

// KnjigaMts slaže popis sredstava po skladištima kao list na A4 vodoravno:
// redak po vrsti iz propisanog popisa, blok od dva stupca po skladištu
// (stanje na dan, dodatne potrebe za nabavom) i zbroj sektora ispred njih —
// isti raspored kao tablica koja se dosad slala rukom.
func KnjigaMts(t *service.TablicaSredstava, nazivSektora string, z ZaglavljeIzvoza) *xlsxw.Knjiga {
	k := &xlsxw.Knjiga{LogoPNG: z.LogoPNG}
	B := xlsxw.T
	stupaca := 5 + 2*len(t.Skladista)
	if stupaca < 8 {
		stupaca = 8
	}
	l := k.NoviList("MTS " + t.Sektor)
	l.Vodoravno = true
	l.Sirine = make([]float64, stupaca)
	l.Sirine[0], l.Sirine[1], l.Sirine[2] = 5, 28, 6
	for c := 3; c < stupaca; c++ {
		l.Sirine[c] = 10
	}
	godina := t.Godina
	zaglavljeLista(l, z, "POPIS SREDSTAVA ZA OBRANU OD POPLAVA PO SKLADIŠTIMA", strings.ToUpper(nazivSektora)+" · stanje na dan "+t.Dan.Format("02.01.2006."), stupaca)

	// zaglavlje tablice: dva reda; skladišta spojena preko dva stupca
	r1 := l.Redak()
	red1 := make([]xlsxw.Celija, stupaca)
	red2 := make([]xlsxw.Celija, stupaca)
	for c := range red1 {
		red1[c], red2[c] = B("", xlsxw.Zaglavlje), B("", xlsxw.Zaglavlje)
	}
	red1[0], red1[1], red1[2] = B("Red. br.", xlsxw.Zaglavlje), B("Vrsta sredstava", xlsxw.Zaglavlje), B("Jed. mj.", xlsxw.Zaglavlje)
	red1[3] = B(strings.ToUpper(nazivSektora)+"\nSVEUKUPNO", xlsxw.Zaglavlje)
	red2[3] = B("Stanje na dan "+t.Dan.Format("02.01.2006."), xlsxw.Zaglavlje)
	red2[4] = B(fmt.Sprintf("Dodatne potrebe za nabavom u %d.", godina), xlsxw.Zaglavlje)
	for i, sk := range t.Skladista {
		c := 5 + 2*i
		naslov := sk.Naziv
		if sk.AreaName != "" {
			naslov = fmt.Sprintf("BP %d - %s\nSkladište: %s", sk.AreaID, strings.ToUpper(sk.AreaName), sk.Naziv)
		}
		if sk.Adresa != "" {
			naslov += "\n" + sk.Adresa
		}
		red1[c] = B(naslov, xlsxw.Zaglavlje)
		red2[c] = B("Stanje na dan "+t.Dan.Format("02.01.2006."), xlsxw.Zaglavlje)
		red2[c+1] = B(fmt.Sprintf("Dodatne potrebe za nabavom u %d.", godina), xlsxw.Zaglavlje)
	}
	l.Dodaj(red1...)
	l.Dodaj(red2...)
	l.Visina(r1, 54)
	l.Visina(r1+1, 40)
	l.Spoji(0, r1, 0, r1+1)
	l.Spoji(1, r1, 1, r1+1)
	l.Spoji(2, r1, 2, r1+1)
	l.Spoji(3, r1, 4, r1)
	for i := range t.Skladista {
		l.Spoji(5+2*i, r1, 6+2*i, r1)
	}
	l.PonoviRetke(r1, r1+1)

	broj := func(v float64, stil int) xlsxw.Celija {
		if v == 0 {
			return B("", stil)
		}
		return xlsxw.N(v, stil)
	}
	for _, g := range models.GrupeSredstava {
		red := make([]xlsxw.Celija, stupaca)
		for c := range red {
			red[c] = B("", xlsxw.TablicaPod)
		}
		red[0], red[1] = B(g.Rimski, xlsxw.TablicaPod), B(g.Naziv, xlsxw.TablicaPod)
		l.Dodaj(red...)
		for _, v := range t.Vrste {
			if v.Grupa != g.ID {
				continue
			}
			r := l.Redak()
			red := make([]xlsxw.Celija, stupaca)
			red[0] = B(strconv.Itoa(v.Redoslijed)+".", xlsxw.TablicaSredina)
			red[1] = B(v.Naziv, xlsxw.Tablica)
			red[2] = B(v.Jedinica, xlsxw.TablicaSredina)
			// zbroj sektora kao formula preko stupaca skladišta, s izračunatom vrijednošću
			var fs, fp []string
			for i := range t.Skladista {
				fs = append(fs, xlsxw.Adresa(5+2*i, r))
				fp = append(fp, xlsxw.Adresa(6+2*i, r))
			}
			if len(t.Skladista) > 0 {
				red[3] = xlsxw.F(strings.Join(fs, "+"), t.UkupnoStanje(v.ID), xlsxw.TablicaBrojPod)
				red[4] = xlsxw.F(strings.Join(fp, "+"), t.UkupnoPotrebe(v.ID), xlsxw.TablicaBrojPod)
			} else {
				red[3], red[4] = B("", xlsxw.TablicaBrojPod), B("", xlsxw.TablicaBrojPod)
			}
			for i, sk := range t.Skladista {
				red[5+2*i] = broj(t.StanjeU(sk.ID, v.ID), xlsxw.TablicaBroj)
				red[6+2*i] = broj(t.PotrebeU(sk.ID, v.ID), xlsxw.TablicaBroj)
			}
			l.Dodaj(red...)
		}
	}

	dodajNaPutuUMts(l, t, stupaca)

	// odakle su stupci: popis ili knjiga
	l.Dodaj()
	var izvori []string
	for _, sk := range t.Skladista {
		izvori = append(izvori, sk.Naziv+": "+t.Izvor(sk.ID))
	}
	napomenaLista(l, fmt.Sprintf("Stupac stanja je iz inventure na taj dan kad je ima (prebrojano), inače iz knjige prometa; potrebe su iz evidencije potreba za nabavom za %d. ", t.Godina)+
		strings.Join(izvori, "; ")+". Vreće su zbrojene prazne i napunjene. Iz programa goCOP.", stupaca, 40)
	potpisiLista(l, z, stupaca, []PotpisnikIzvoza{{Funkcija: "sastavio"}, {Funkcija: "rukovoditelj obrane od poplava " + models.Terms().Lower("sektor") + "a " + t.Sektor}})
	return k
}

// vrstaPosiljke je naziv vrste s oblikom kad se vrsta vodi u više oblika
func vrstaPosiljke(s models.Promet) string {
	if s.Oblik == "" {
		return s.VrstaNaziv
	}
	return s.VrstaNaziv + " (" + models.OblikNaziv(s.Oblik) + ")"
}

// mjestoPosiljke dodaje oznaku sektora kad je mjesto u drugom sektoru od tablice
func mjestoPosiljke(naziv, sektorMjesta, sektorTablice string) string {
	if sektorMjesta != "" && sektorTablice != "" && sektorMjesta != sektorTablice {
		return naziv + " (sektor " + sektorMjesta + ")"
	}
	return naziv
}

// dodajNaPutuUMts dodaje ispod tablice za Glavni centar zaseban popis robe na
// putu na dan tablice; kad ničega nema, ne dodaje ništa.
func dodajNaPutuUMts(l *xlsxw.List, t *service.TablicaSredstava, stupaca int) {
	if t.NaPutuGreska != "" {
		napomenaLista(l, t.NaPutuGreska, stupaca, 24)
		return
	}
	if len(t.NaPutu) == 0 {
		return
	}
	B := xlsxw.T
	l.Dodaj()
	rNaslov := l.Redak()
	naslovRed := make([]xlsxw.Celija, stupaca)
	for c := range naslovRed {
		naslovRed[c] = B("", xlsxw.TablicaPod)
	}
	naslovRed[0] = B("ROBA NA PUTU NA DAN "+t.Dan.Format("02.01.2006."), xlsxw.TablicaPod)
	l.Dodaj(naslovRed...)
	l.Spoji(0, rNaslov, stupaca-1, rNaslov)

	rGlava := l.Redak()
	glava := redakNaPutuCelije(stupaca, xlsxw.Zaglavlje,
		B("R. br.", xlsxw.Zaglavlje), B("Vrsta sredstva", xlsxw.Zaglavlje), B("Jed. mj.", xlsxw.Zaglavlje),
		B("Količina", xlsxw.Zaglavlje), B("Iz skladišta", xlsxw.Zaglavlje), B("U skladište", xlsxw.Zaglavlje), B("Dan slanja", xlsxw.Zaglavlje))
	l.Dodaj(glava...)
	spojiRedakNaPutu(l, rGlava, stupaca)
	l.Visina(rGlava, 24)

	for i, p := range t.NaPutu {
		r := l.Redak()
		odakle := mjestoPosiljke(p.Slanje.MjestoNaziv(), p.Slanje.Sektor, t.Sektor)
		kamo := mjestoPosiljke(p.Slanje.PremaNaziv(), p.PremaSektor, t.Sektor)
		red := redakNaPutuCelije(stupaca, xlsxw.TablicaTekst,
			B(strconv.Itoa(i+1)+".", xlsxw.TablicaSredina), B(vrstaPosiljke(p.Slanje), xlsxw.TablicaTekst),
			B(p.Slanje.Jedinica, xlsxw.TablicaSredina), xlsxw.N(p.NaPutu(), xlsxw.TablicaBroj),
			B(odakle, xlsxw.TablicaTekst), B(kamo, xlsxw.TablicaTekst), B(p.Slanje.Datum.Format("02.01.2006."), xlsxw.TablicaSredina))
		l.Dodaj(red...)
		spojiRedakNaPutu(l, r, stupaca)
	}
}

func redakNaPutuCelije(stupaca, stilPrazno int, rbr, vrsta, jed, kol, odakle, kamo, dan xlsxw.Celija) []xlsxw.Celija {
	red := make([]xlsxw.Celija, stupaca)
	for c := range red {
		red[c] = xlsxw.T("", stilPrazno)
	}
	red[0], red[1], red[2], red[3] = rbr, vrsta, jed, kol
	red[4], red[6], red[stupaca-1] = odakle, kamo, dan
	return red
}

func spojiRedakNaPutu(l *xlsxw.List, r, stupaca int) {
	l.Spoji(4, r, 5, r)
	if stupaca-2 > 6 {
		l.Spoji(6, r, stupaca-2, r)
	}
}

// drugoMjestoPotvrde je mjesto zahvata osim skladišta: teren ili skladište u
// koje se prenosi. Roba na putu ga nosi na retku slanja, i prije zaprimanja.
func drugoMjestoPotvrde(redci []models.Promet, sk *models.Skladiste) (oznaka, naziv string) {
	for _, x := range redci {
		switch {
		case x.IdeNaPut():
			return mjestoSlanja(x)
		case x.SkladisteID == "":
			return "Mjesto na terenu", x.MjestoNaziv()
		case sk != nil && x.SkladisteID != sk.ID && x.SkladisteNaziv != "":
			return "U skladište", x.SkladisteNaziv
		}
	}
	return "", ""
}

// mjestoSlanja je drugo mjesto retka slanja na put: kod povrata teren odakle
// je roba krenula (skladište prima), inače odredište
func mjestoSlanja(x models.Promet) (oznaka, naziv string) {
	switch {
	case x.SkladisteID == "":
		return "Mjesto na terenu", x.MjestoNaziv()
	case x.PremaSkladisteID != "":
		return "U skladište", x.PremaNaziv()
	default:
		return "Mjesto na terenu", x.PremaNaziv()
	}
}
