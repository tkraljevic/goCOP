package web

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/hidroview"
	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/posta"
	"gocop/internal/repository"
	"gocop/internal/uvoz/hvpovijest"
	"gocop/internal/uvoz/izvori"
)

// Posebni izvori na stranici Unos u arhivu: formati koje općenita vrata ne
// prepoznaju, jer iz jedne datoteke nastaje više nizova ili nosi i krivulje i
// korito (ARSO, eHYD, GKD, PEGELONLINE, SEBA, HIS-2000, godišnjaci RHMZ-a), i
// povijest letve s HydroViewa. Red je isti kao na vratima: pregled bez
// upisa, pa potvrda, pa upis i gradnja letve u pozadini.

// najveciUvozIzvora je granica za sve datoteke jednog uvoza zajedno. Izvoz
// postaje iz HIS-2000 zna imati desetke datoteka, a godišnjak je PDF.
const najveciUvozIzvora = 256 << 20

type cekaIzvor struct {
	format   string
	zadatak  izvori.Zadatak
	datoteke []izvori.Datoteka
	istice   time.Time
	korisnik string
}

type izvoriUTijeku struct {
	sync.Mutex
	m map[string]cekaIzvor
}

var uvoziIzvora = izvoriUTijeku{m: map[string]cekaIzvor{}}

func (u *izvoriUTijeku) spremi(id string, c cekaIzvor) {
	u.Lock()
	defer u.Unlock()
	sad := time.Now()
	for k, v := range u.m {
		if sad.After(v.istice) {
			delete(u.m, k)
		}
	}
	c.istice = sad.Add(trajanjeUvoza)
	u.m[id] = c
}

func (u *izvoriUTijeku) uzmi(id, korisnik string) (cekaIzvor, bool) {
	u.Lock()
	defer u.Unlock()
	v, ima := u.m[id]
	if !ima || time.Now().After(v.istice) || v.korisnik != korisnik {
		return cekaIzvor{}, false
	}
	return v, true
}

func (u *izvoriUTijeku) makni(id string) {
	u.Lock()
	defer u.Unlock()
	delete(u.m, id)
}

// PregledIzvora je ono što čovjek vidi prije potvrde uvoza iz posebnog izvora.
type PregledIzvora struct {
	Id       string
	Format   izvori.Format
	Zadatak  izvori.Zadatak
	Datoteke []string
	Letve    []string
	Nizovi   []izvori.NizUvoza // što bi upis promijenio u nizovima koje arhiva već ima
	Dnevnik  string
}

// NudiZamjenu kaže bira li se između dopune i zamjene: izvor je nudi, a
// arhiva barem jedan od nizova već ima.
func (p PregledIzvora) NudiZamjenu() bool {
	return p.Format.Zamjena && slices.ContainsFunc(p.Nizovi, func(n izvori.NizUvoza) bool {
		return n.Zateceno > 0 || n.Greska != ""
	})
}

// SetHidroView daje vratima račun za HydroView, za preuzimanje povijesti.
// Račun je isti kojim poslužitelj preuzima živa očitanja: letvin, a kad ga
// nema, račun čvora.
func (h *UvozHandler) SetHidroView(racuni func() *repository.HidroViewRepository, kljuc func() []byte,
	nazivLetve func(ctx context.Context, letva string) string) {
	h.hvRacuni, h.hvKljuc, h.nazivLetve = racuni, kljuc, nazivLetve
}

func (h *UvozHandler) hidroviewRadi() bool {
	return h.hvRacuni != nil && h.hvKljuc != nil && h.hvRacuni() != nil && len(h.hvKljuc()) > 0
}

// racunHV otključa račun kojim se letva čita. Adresa je uvijek sustav
// Hrvatskih voda: adresa spremljena uz račun u ranijim izdanjima se ne
// koristi, da lozinka ne ode drugamo.
func (h *UvozHandler) racunHV(ctx context.Context, letva string) (korisnik, lozinka, adresa string, err error) {
	if !h.hidroviewRadi() {
		return "", "", "", fmt.Errorf("račun za HydroView nije upisan na ovom računalu (Administracija → Telemetrija)")
	}
	r, err := h.hvRacuni().Racun(ctx, letva)
	if err != nil {
		return "", "", "", err
	}
	if r == nil {
		return "", "", "", fmt.Errorf("račun za HydroView nije upisan na ovom računalu (Administracija → Telemetrija)")
	}
	loz, err := posta.Otkljucaj(h.hvKljuc(), r.Lozinka)
	if err != nil {
		return "", "", "", fmt.Errorf("lozinka računa se ne da otključati: %w", err)
	}
	return r.Korisnik, loz, h.adresaHV(), nil
}

// adresaHV je adresa HydroViewa s koje se preuzima povijest
func (h *UvozHandler) adresaHV() string {
	if h.hvAdresa != "" {
		return h.hvAdresa
	}
	return hidroview.ZadanaAdresa
}

// zadatakIzObrasca slaže zadatak iz obrasca. Letva koja u stablu već stoji
// uvozi se u svoj sliv, što god obrazac kaže; sliv iz obrasca vrijedi samo za
// novu letvu.
func zadatakIzObrasca(r *http.Request, koren string, slivZa map[string]string) izvori.Zadatak {
	v := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	z := izvori.Zadatak{Koren: koren, Sliv: v("sliv"), Letva: v("letva"), Izvor: v("izvor"),
		Velicina: v("velicina"), Postaje: v("postaje"), Zamijeni: v("zamijeni") == "1"}
	z.Sliv = slivLetve(z.Letva, z.Sliv, slivZa)
	return z
}

// slivLetve je sliv u kojem letva stoji u stablu, a za novu letvu upisani.
func slivLetve(letva, upisani string, slivZa map[string]string) string {
	if s, ima := slivZa[letva]; ima {
		return s
	}
	return upisani
}

// smijeSveLetve provjerava pravo na svaku letvu na koju uvoz piše i vraća
// te letve.
func (h *UvozHandler) smijeSveLetve(perms *models.UserPermissions, f izvori.Format, z izvori.Zadatak) ([]string, error) {
	letve, err := f.LetveZadatka(z)
	if err != nil {
		return nil, err
	}
	for _, l := range letve {
		if err := h.provjeriPravoLetve(perms, l,
			fmt.Sprintf("letva %s nije na tvojim dionicama — njezine podatke uvozi administrator njezina područja", l)); err != nil {
			return nil, err
		}
	}
	return letve, nil
}

// pripremiZadatakIzvora provjerava pravo uvoza i za izvoz HIS-2000 dopunjava
// kote nule letve radi prepoznavanja visinskog sustava snimki korita.
func (h *UvozHandler) pripremiZadatakIzvora(d *UvozPageData, f izvori.Format, z *izvori.Zadatak) error {
	if err := h.smijeUvesti(d, f, *z); err != nil {
		return err
	}
	if f.Kod != "his2000" {
		return nil
	}
	var err error
	z.KotaStara, z.KotaNova, err = h.koteZaLetvu(z.Letva)
	return err
}

// PregledIzvora čita odabrane datoteke i pokazuje što bi se zapisalo. Ništa
// se ne upisuje: datoteke čekaju potvrdu pola sata.
func (h *UvozHandler) PregledIzvora(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, najveciUvozIzvora+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		d.ErrorMessage = "datoteke se nisu dale pročitati: " + err.Error()
		h.pisi(w, d)
		return
	}
	f, ima := izvori.Nadji(r.FormValue("format"))
	if !ima {
		d.ErrorMessage = "Nije odabran izvor."
		h.pisi(w, d)
		return
	}
	z := zadatakIzObrasca(r, d.PodaciDir, d.SlivZa)
	if err := h.pripremiZadatakIzvora(&d, f, &z); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	var dat []izvori.Datoteka
	var ukupno int64
	for _, zag := range r.MultipartForm.File["datoteke"] {
		ukupno += zag.Size
		if ukupno > najveciUvozIzvora {
			d.ErrorMessage = fmt.Sprintf("Datoteke zajedno prelaze %d MB.", najveciUvozIzvora>>20)
			h.pisi(w, d)
			return
		}
		fd, err := zag.Open()
		if err != nil {
			d.ErrorMessage = err.Error()
			h.pisi(w, d)
			return
		}
		b, err := procitajDatoteku(fd, najveciUvozIzvora)
		fd.Close()
		if err != nil {
			d.ErrorMessage = err.Error()
			h.pisi(w, d)
			return
		}
		dat = append(dat, izvori.Datoteka{Ime: zag.Filename, Sadrzaj: b})
	}
	z.Probno = true
	var dnevnik strings.Builder
	ishod, err := f.UveziUz(r.Context(), dat, z, &dnevnik)
	if err != nil {
		d.ErrorMessage = err.Error()
		d.Dnevnik = dnevnik.String()
		h.pisi(w, d)
		return
	}
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	z.Probno = false
	id := novIdUvoza()
	uvoziIzvora.spremi(id, cekaIzvor{format: f.Kod, zadatak: z, datoteke: dat, korisnik: korisnik})
	p := &PregledIzvora{Id: id, Format: f, Zadatak: z, Letve: ishod.Letve, Nizovi: ishod.Nizovi, Dnevnik: dnevnik.String()}
	for _, x := range dat {
		p.Datoteke = append(p.Datoteke, x.Ime)
	}
	d.IzvorPregled = p
	h.pisi(w, d)
}

// UpisiIzvor upisuje potvrđeni uvoz i gradi pogođene letve u pozadini.
func (h *UvozHandler) UpisiIzvor(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		return
	}
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	id := r.FormValue("id")
	c, ima := uvoziIzvora.uzmi(id, korisnik)
	if !ima {
		d.ErrorMessage = "Odabir je istekao ili više ne postoji. Odaberi datoteke ponovno."
		h.pisi(w, d)
		return
	}
	// Sliv se određuje ponovno: letva koja se u međuvremenu pojavila u stablu
	// upisuje se u svoj sliv, a ne u onaj iz obrasca.
	c.zadatak.Sliv = slivLetve(c.zadatak.Letva, c.zadatak.Sliv, d.SlivZa)
	f, _ := izvori.Nadji(c.format)
	if err := h.pripremiZadatakIzvora(&d, f, &c.zadatak); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	if f.Zamjena {
		// Zamjena vrijedi samo kad je izabrana na pregledu, uz brojke o tome
		// što nestaje; sve drugo je dopuna.
		c.zadatak.Zamijeni = r.FormValue("nacin") == "zamijeni"
	}
	uvoziIzvora.makni(id)
	p := h.poslovi.Pokreni("Uvoz: "+f.Naziv, korisnik, "/administracija/uvoz-niza?posao={id}",
		func(p *poslovi.Posao) error {
			ishod, err := f.Uvezi(c.datoteke, c.zadatak, p)
			if err != nil {
				return err
			}
			return h.izgradiLetveUz(p, ishod.Letve, c.zadatak.Izvor, ishod.His, "", zamjeneIzvora(f, c.zadatak, ishod.Nizovi)...)
		})
	d.PosaoID, d.PosaoNaziv = p.ID, p.Naziv
	h.pisi(w, d)
}

// zamjeneIzvora vraća nizove koje je uvoz posebnog izvora izričito zamijenio.
func zamjeneIzvora(f izvori.Format, z izvori.Zadatak, nizovi []izvori.NizUvoza) []arhiva.ZamjenaNiza {
	if !f.Zamjena || !z.Zamijeni {
		return nil
	}
	izvor := cmp.Or(z.Izvor, f.ZadaniIzvor)
	out := make([]arhiva.ZamjenaNiza, 0, len(nizovi))
	for _, n := range nizovi {
		out = append(out, arhiva.ZamjenaNiza{Letva: n.Letva, Izvor: izvor, Velicina: n.Velicina, Vrsta: n.Vrsta})
	}
	return out
}

// izgradiLetveUz gradi letve na koje je uvoz pisao i zaključi posao, kao i
// općenita vrata: datoteka koja leži u stablu a nije ušla u arhivu nigdje se
// ne vidi. Kad su zadane izričite zamjene nizova, prosljeđuje ih gradnji.
func (h *UvozHandler) izgradiLetveUz(p *poslovi.Posao, letve []string, izvor string, his *izvori.HisDatoteke, dodatak string, zamjene ...arhiva.ZamjenaNiza) error {
	ishod := &ishodUvoza{}
	var uKvaru []arhiva.NizUKvaru
	for i, l := range letve {
		p.Korak("gradim letvu "+l, i, len(letve))
		izvj, err := h.izgradiLetvu(l, p, zamjene...)
		if err != nil {
			return greskaGradnje(fmt.Errorf("datoteke su zapisane, ali gradnja letve %s nije uspjela: %w", l, err),
				append(uKvaru, izvj.CijeliUKvar...))
		}
		ishod.Letva = l
		ishod.Sirotani = append(ishod.Sirotani, izvj.Sirotani...)
		uKvaru = append(uKvaru, izvj.CijeliUKvar...)
	}
	h.dopuniIshodGradnje(p, letve, izvor, ishod)
	if his != nil {
		p.Zavrsi(sazetakHIS(his, letve)+CijeliUKvarRijecima(uKvaru)+dodatak, ishod)
		return nil
	}
	p.Zavrsi(fmt.Sprintf("Upisano i ponovno izgrađeno: %s.", strings.Join(letve, ", "))+CijeliUKvarRijecima(uKvaru)+dodatak, ishod)
	return nil
}

// dopuniIshodGradnje bilježi čeka li izvor ulazak u spoj i provjerava bi li
// se izdanje jedine izgrađene letve promijenilo.
func (h *UvozHandler) dopuniIshodGradnje(p *poslovi.Posao, letve []string, izvor string, ishod *ishodUvoza) {
	if izvor != "" && !h.izvorUlaziUSpoj(izvor) {
		ishod.Cekaizvor = izvor
	}
	if len(letve) == 1 && h.izdavanjeRadi() {
		p.Korak("gledam bi li se izdanje promijenilo", 0, 0)
		if iz, err := h.izdaj(letve[0], true, io.Discard); err == nil {
			ishod.Izdanja = &iz
		}
	}
}

// sazetakHIS je završna poruka uvoza iz HIS-2000: cijelim rečenicama kaže
// koliko je datoteka upisano, ostavljeno zatečeno, sporno i preskočeno. Kad
// nije upisano ništa, to piše prvo, a gradnja letve se ne spominje.
func sazetakHIS(his *izvori.HisDatoteke, letve []string) string {
	var rec []string
	if his.Upisano == 0 {
		rec = append(rec, "Ništa nije upisano.")
	} else {
		rec = append(rec, fmt.Sprintf("%s %d %s.",
			models.UzBrojHR(his.Upisano, "Upisana je", "Upisane su", "Upisano je"),
			his.Upisano, models.UzBrojHR(his.Upisano, "datoteka", "datoteke", "datoteka")))
	}
	if his.Sporno > 0 {
		rec = append(rec, fmt.Sprintf("U %d %s vrijednosti se razlikuju od zatečenih, pa je ostalo što je bilo.",
			his.Sporno, models.UzBrojHR(his.Sporno, "datoteci", "datoteke", "datoteka")))
		rec = append(rec, "Ako su nove točne, ponovi uvoz i označi „prepiši zatečeni niz i kad se vrijednosti razlikuju”.")
	}
	if his.Ostavljeno > 0 {
		rec = append(rec, fmt.Sprintf("%s jer u novom izvozu nema svih podataka koje već imamo.", models.UzBrojHR(his.Ostavljeno,
			fmt.Sprintf("%d datoteka ostala je kakva jest", his.Ostavljeno),
			fmt.Sprintf("%d datoteke ostale su kakve jesu", his.Ostavljeno),
			fmt.Sprintf("%d datoteka ostalo je kakve jesu", his.Ostavljeno))))
	}
	if his.Preskoceno > 0 {
		rec = append(rec, fmt.Sprintf("%s %d %s; razlozi su u ispisu posla.",
			models.UzBrojHR(his.Preskoceno, "Preskočena je", "Preskočene su", "Preskočeno je"),
			his.Preskoceno, models.UzBrojHR(his.Preskoceno, "datoteka", "datoteke", "datoteka")))
	}
	if his.Upisano > 0 {
		rec = append(rec, velikimSlovom(strings.Join(letve, ", "))+" je ponovno izgrađena.")
	}
	return strings.Join(rec, " ")
}

// zabranaPovijesti kaže zašto se povijest s HydroViewa ne smije uvesti:
// letvu uvozi onaj tko je smije dirati, a u novi sliv samo globalni
// administrator (smijeSliv). Prazno znači da smije.
func (h *UvozHandler) zabranaPovijesti(d *UvozPageData, letva, sliv string) string {
	if err := h.provjeriPravoLetve(d.Permissions, letva,
		"Nemaš pravo uvoziti podatke letve "+letva+" — uvozi ih administrator njezina područja."); err != nil {
		return err.Error()
	}
	if err := d.smijeSliv(sliv, []string{letva}); err != nil {
		return velikimSlovom(err.Error()) + "."
	}
	return ""
}

// PreuzmiHidroView preuzima povijest letve s HydroViewa za zadano razdoblje
// i dopisuje je u arhivu. Dopuna ne može ništa odnijeti, pa ide odmah kao
// posao; „Samo provjeri” pokaže što bi se preuzelo bez upisa.
func (h *UvozHandler) PreuzmiHidroView(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		return
	}
	if err := r.ParseForm(); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	v := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	z := hvpovijest.Zadatak{Koren: d.PodaciDir, Letva: v("letva"), Sliv: v("sliv"), Naziv: v("naziv"),
		Izvor: v("izvor"), Zaokruzi: -1, Probno: v("probno") == "1"}
	if err := d.stabloCitljivo(); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	z.Sliv = slivLetve(z.Letva, z.Sliv, d.SlivZa)
	if z.Letva == "" || z.Sliv == "" {
		d.ErrorMessage = "Trebaju letva i sliv."
		h.pisi(w, d)
		return
	}
	if poruka := h.zabranaPovijesti(&d, z.Letva, z.Sliv); poruka != "" {
		d.ErrorMessage = poruka
		h.pisi(w, d)
		return
	}
	if z.Naziv == "" && h.nazivLetve != nil {
		z.Naziv = h.nazivLetve(r.Context(), z.Letva)
	}
	if z.Naziv == "" {
		z.Naziv = z.Letva
	}
	z.Od, z.Do = time.Now().AddDate(0, 0, -30), time.Now()
	if s := v("od"); s != "" {
		t, err := time.ParseInLocation("2006-01-02", s, models.Zagreb)
		if err != nil {
			d.ErrorMessage = "Datum od nije pravilan."
			h.pisi(w, d)
			return
		}
		z.Od = t
	}
	if s := v("do"); s != "" {
		t, err := time.ParseInLocation("2006-01-02", s, models.Zagreb)
		if err != nil {
			d.ErrorMessage = "Datum do nije pravilan."
			h.pisi(w, d)
			return
		}
		z.Do = t.AddDate(0, 0, 1) // do kraja tog dana
	}
	if !z.Od.Before(z.Do) {
		d.ErrorMessage = "Razdoblje je prazno: datum od mora biti prije datuma do."
		h.pisi(w, d)
		return
	}
	korisnikHV, lozinka, adresa, err := h.racunHV(r.Context(), z.Letva)
	if err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	naziv := "Povijest s HydroViewa: " + z.Letva
	if z.Probno {
		naziv = "Provjera HydroViewa: " + z.Letva
	}
	p := h.poslovi.Pokreni(naziv, korisnik, "/administracija/uvoz-niza?posao={id}",
		func(p *poslovi.Posao) error {
			ctx, otkazi := context.WithTimeout(context.Background(), 30*time.Minute)
			defer otkazi()
			k := &hidroview.Klijent{Adresa: adresa}
			p.Korak("prijava na HydroView", 0, 0)
			if err := k.Prijava(ctx, korisnikHV, lozinka); err != nil {
				return fmt.Errorf("prijava: %w", err)
			}
			z.Dnevnik = p
			p.Korak("preuzimam "+z.Naziv, 0, 0)
			ishod, err := hvpovijest.Preuzmi(ctx, k, z)
			if err != nil {
				return err
			}
			return h.zavrsiHidroView(p, z, ishod)
		})
	d.PosaoID, d.PosaoNaziv = p.ID, p.Naziv
	h.pisi(w, d)
}

func (h *UvozHandler) zavrsiHidroView(p *poslovi.Posao, z hvpovijest.Zadatak, ishod hvpovijest.Ishod) error {
	napomena := napomenaNeuspjelihHV(ishod.Neuspjele)
	if z.Probno || len(ishod.Zapisano) == 0 {
		p.Zavrsi(fmt.Sprintf("Na HydroViewu za %s ima %d %s u razdoblju; ništa nije zapisano.",
			z.Letva, ishod.Vrijednosti, models.UzBrojHR(ishod.Vrijednosti, "vrijednost", "vrijednosti", "vrijednosti"))+napomena, nil)
		return nil
	}
	return h.izgradiLetveUz(p, []string{z.Letva}, "", nil, napomena)
}

func napomenaNeuspjelihHV(neuspjele []string) string {
	if len(neuspjele) == 0 {
		return ""
	}
	return fmt.Sprintf(" %s: %s. Posao možeš ponoviti.",
		models.UzBrojHR(len(neuspjele), "Nije preuzeta veličina", "Nisu preuzete veličine", "Nisu preuzete veličine"),
		strings.Join(neuspjele, ", "))
}
