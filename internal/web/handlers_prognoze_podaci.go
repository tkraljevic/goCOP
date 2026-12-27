package web

import (
	"context"
	"encoding/csv"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	webassets "gocop/web"
)

// Podaci za ponavljanje računa: tko model proučava izvan aplikacije treba
// sirove parove prognoza–mjerenje, a ne naše brojke. Dva izvoza: izdane
// prognoze iz žive baze, spojene s izmjerenim vrijednostima, i datoteke
// provjere unatrag koje zapiše provjeri-prognozu -csv u mapu podataka.

// IzvozDatoteka je jedna datoteka za preuzimanje na stranici „O prognozi”.
type IzvozDatoteka struct {
	Naziv, URL, Opis string
	Velicina         string
}

// reHindcast dopušta samo datoteke koje alat zapisuje, i samo po imenu — nikakav put.
var reHindcast = regexp.MustCompile(`^hindcast[A-Za-z0-9_.-]*\.(csv|zip)$`)

// reOpisModela je PDF opisa modela za stručnjake, koji se na računalo kopira
// ručno; nikad nije u repozitoriju
var reOpisModela = regexp.MustCompile(`^opis-modela[A-Za-z0-9_.-]*\.pdf$`)

// samoZaDjelatnike je poruka kad opis modela ili R skriptu otvori netko tko
// nije djelatnik
const samoZaDjelatnike = "Ovaj dokument je samo za djelatnike."

// vidiOpisModela kaže je li račun djelatnik: globalni administrator ili
// račun s barem jednom važećom dužnošću poznate uloge koja nije Gost
// (preglednik, vanjski suradnici i analitičar jesu). Samo on vidi opis
// modela i R skriptu, po Odlukama od 19. 12. 2026.; analitičar po Odlukama
// od 20. 12. 2026. Gost (civilna zaštita, uprava, mediji), račun kojem je
// dužnost istekla, račun s nepoznatom ili praznom ulogom i račun bez prava
// ga ne vide.
func vidiOpisModela(p *models.UserPermissions, sad time.Time) bool {
	if p == nil {
		return false
	}
	return p.IsGlobalAdmin || slices.ContainsFunc(models.VazecaZaduzenja(p.User.Duties, sad),
		func(d models.Duty) bool { return d.Role != models.RoleGuest && d.Role.Poznata() })
}

// vidiOpisModelaZahtjev kaže smije li prijavljeni račun vidjeti opis modela
func vidiOpisModelaZahtjev(r *http.Request) bool {
	p, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	return vidiOpisModela(p, time.Now())
}

// SetPodaciDir daje stranici mapu u kojoj alati ostavljaju datoteke provjere
// unatrag; traži se pri svakom pozivu, jer se putanja baze veže poslije ruta.
func (h *PrognozeHandler) SetPodaciDir(dir func() string) { h.podaciDir = dir }

// izvozi nabraja što se s „O prognozi” može preuzeti; R skriptu i opis
// modela samo djelatniku.
func (h *PrognozeHandler) izvozi(djelatnik bool) []IzvozDatoteka {
	do := time.Now().In(models.Zagreb)
	od := do.AddDate(0, -1, 0)
	out := []IzvozDatoteka{{
		Naziv: "izdanja.csv",
		URL:   "/prognoze/izdanja.csv?od=" + od.Format("2006-01-02") + "&do=" + do.Format("2006-01-02"),
		Opis: "izdane prognoze iz žive baze za zadnjih mjesec dana (parametri od i do u adresi), " +
			"svaki sat izdanja i svaki ciljni sat, s izmjerenom vrijednošću gdje je poznata, bez sati u kvaru",
	}}
	if djelatnik {
		out = append(out, IzvozDatoteka{Naziv: "mjere.R", URL: "/prognoze/mjere.R",
			Opis: "R skripta za RStudio: iz izdanja.csv i datoteka provjere unatrag s ove stranice računa " +
				"koliko je prognoza točna za svaki doseg i koliko je promašila vrh vala."})
	}
	if h.podaciDir == nil {
		return out
	}
	return append(out, datotekeIzMape(h.podaciDir(), djelatnik)...)
}

// datotekeIzMape su opisi modela pa datoteke provjere unatrag iz mape
// podataka, svaka skupina poredana po imenu. Opis modela samo djelatnik.
func datotekeIzMape(dir string, djelatnik bool) []IzvozDatoteka {
	if dir == "" {
		return nil
	}
	unosi, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var opisi, datoteke []IzvozDatoteka
	for _, u := range unosi {
		info, err := u.Info()
		if err != nil || u.IsDir() {
			continue
		}
		switch ime := u.Name(); {
		case reOpisModela.MatchString(ime) && djelatnik:
			opisi = append(opisi, stavkaIzMape(info, "Opis modela za stručnjake (PDF): kako model radi, "+
				"gdje griješi i otvorena pitanja (zapisano "+info.ModTime().In(models.Zagreb).Format("2. 1. 2006.")+")"))
		case reHindcast.MatchString(ime):
			datoteke = append(datoteke, stavkaIzMape(info,
				opisProvjere(ime)+" (zapisano "+info.ModTime().In(models.Zagreb).Format("2. 1. 2006.")+")"))
		}
	}
	sort.Slice(opisi, func(i, j int) bool { return opisi[i].Naziv < opisi[j].Naziv })
	sort.Slice(datoteke, func(i, j int) bool { return datoteke[i].Naziv < datoteke[j].Naziv })
	return append(opisi, datoteke...)
}

// stavkaIzMape je datoteka iz mape podataka na popisu za preuzimanje
func stavkaIzMape(info os.FileInfo, opis string) IzvozDatoteka {
	return IzvozDatoteka{Naziv: info.Name(), URL: "/prognoze/podaci/" + info.Name(), Opis: opis,
		Velicina: velicinaDatoteke(info.Size())}
}

// opisProvjere kaže što je u datoteci provjere unatrag, po imenu
func opisProvjere(ime string) string {
	switch {
	case strings.Contains(ime, "valovi_nizovi"):
		return "provjera na poplavnim valovima: za svaki val zaseban CSV s cijelim nizom — svako izdanje kroz val (svakih 6 h, od 10 dana prije vrha do 3 poslije), svaki sat unaprijed do 96 h, uz izmjereno; model koji val nije vidio"
	case strings.Contains(ime, "valovi_sazetak"):
		return "provjera na poplavnim valovima, sažetak: najavljeni vrh 24/48/72/96 h unaprijed (vrsta „vrh”) i promašaj kroz val (vrsta „kroz”), uz postojanost; model koji val nije vidio"
	}
	return "provjera unatrag: prognoza puštena kroz arhivu, izdanje po izdanje, uz izmjerenu vrijednost i postojanost"
}

func velicinaDatoteke(b int64) string {
	switch {
	case b >= 1<<20:
		return brojHRf(float64(b)/(1<<20), 1) + " MB"
	case b >= 1<<10:
		return brojHRf(float64(b)/(1<<10), 0) + " kB"
	}
	return strconv.FormatInt(b, 10) + " B"
}

// PosluziPodatke šalje jednu datoteku provjere unatrag ili opis modela iz
// mape podataka. Opis modela dobiva samo djelatnik.
func (h *PrognozeHandler) PosluziPodatke(w http.ResponseWriter, r *http.Request) {
	ime := r.PathValue("ime")
	opis := reOpisModela.MatchString(ime)
	if h.podaciDir == nil || !opis && !reHindcast.MatchString(ime) {
		http.NotFound(w, r)
		return
	}
	if opis && !vidiOpisModelaZahtjev(r) {
		http.Error(w, samoZaDjelatnike, http.StatusForbidden)
		return
	}
	put := filepath.Join(h.podaciDir(), ime)
	if _, err := os.Stat(put); err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case opis:
		w.Header().Set("Content-Type", "application/pdf")
	case strings.HasSuffix(ime, ".zip"):
		w.Header().Set("Content-Type", "application/zip")
	default:
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+ime+`"`)
	http.ServeFile(w, r, put)
}

// PosluziMjereR šalje R skriptu ugrađenu u program, samo djelatniku.
func (h *PrognozeHandler) PosluziMjereR(w http.ResponseWriter, r *http.Request) {
	if !vidiOpisModelaZahtjev(r) {
		http.Error(w, samoZaDjelatnike, http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="mjere.R"`)
	w.Write(webassets.MjereR)
}

// razdobljeIzdanja čita datume od i do iz upita za izdanja.csv (zadano zadnji
// mjesec, najviše godina odjednom).
func razdobljeIzdanja(r *http.Request) (od, do time.Time) {
	do = time.Now().In(models.Zagreb)
	od = do.AddDate(0, -1, 0)
	if v := r.URL.Query().Get("od"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, models.Zagreb); err == nil {
			od = t
		}
	}
	if v := r.URL.Query().Get("do"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, models.Zagreb); err == nil {
			do = t.AddDate(0, 0, 1)
		}
	}
	if do.Sub(od) > 366*24*time.Hour {
		od = do.AddDate(-1, 0, 0)
	}
	return od, do
}

// IzvoziIzdanja šalje izdane prognoze iz žive baze kao CSV, spojene s
// izmjerenim vrijednostima. Razdoblje se odnosi na sat izdanja; zadano je
// zadnjih mjesec dana, a najviše se daje godina odjednom.
func (h *PrognozeHandler) IzvoziIzdanja(w http.ResponseWriter, r *http.Request) {
	var c *CitacPrognoza
	if h.citac != nil {
		c = h.citac()
	}
	if c == nil {
		http.Error(w, "baza prognoza nije otvorena", http.StatusNotFound)
		return
	}
	od, do := razdobljeIzdanja(r)
	izdane, err := c.Izdanja(od, do)
	if err != nil {
		log.Printf("izvoz izdanja: čitanje izdanih prognoza: %v", err)
		redirectWith(w, r, "/prognoze/o-prognozi#suradnja", "error", "Izdanja prognoza trenutačno se ne daju pročitati. Pokušaj ponovno.")
		return
	}
	postaje := h.postaje(r.Context())
	mjereno, razlozi := h.mjerenoZaIzvoz(r.Context(), postaje, izdane)
	// Vrijeme izvoza je u svakom retku: kad se preuzimanja preklapaju, skripta
	// za svaki sat uzme ono što kaže najnoviji izvoz (mjere.R).
	izvezeno := time.Now().UTC().Format("2006-01-02 15:04")

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="izdanja_%s_%s.csv"`,
		od.Format("2006-01-02"), do.AddDate(0, 0, -1).Format("2006-01-02")))
	// BOM da Excel prepozna UTF-8, i točka-zarez kako ga hrvatske postavke čitaju.
	w.Write([]byte("\ufeff"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"izdano_utc", "letva", "velicina", "ciljni_utc", "doseg_h", "prognoza", "dolje", "gore",
		"model", "iz_krivulje", "izmjereno", "razlog", "izvezeno_utc"})
	for _, i := range izdane {
		red := []string{
			time.Unix(i.Izdano*3600, 0).UTC().Format("2006-01-02 15:04"),
			csvSiguran(i.Letva), csvSiguran(i.Velicina),
			time.Unix(i.Ciljni*3600, 0).UTC().Format("2006-01-02 15:04"),
			strconv.FormatInt(i.Ciljni-i.Izdano, 10),
			broj(i.Vrijednost), broj(i.Dolje), broj(i.Gore), csvSiguran(i.Model), daNe(i.Racunata), "", csvSiguran(razlozi[i.Letva]), izvezeno,
		}
		if v, ima := mjereno[prognoza.Izvor{Letva: i.Letva, Velicina: i.Velicina}][i.Ciljni]; ima {
			red[10] = broj(v)
		}
		cw.Write(red)
	}
	cw.Flush()
}

func broj(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }

func daNe(b bool) string {
	if b {
		return "da"
	}
	return "ne"
}

// RazlogBezProvjere stoji u izdanja.csv uz letvu koja je ostala bez
// izmjerenog jer se mjerenja ili kvar mjernog uređaja nisu dali provjeriti.
const RazlogBezProvjere = "kvar mjernog uređaja nije se dao provjeriti"

// mjerenoZaIzvoz čita izmjerene vrijednosti letvi iz izvoza, po satu
// (mjerenoLetve). Letva kojoj se mjerenja ili kvar ne daju provjeriti ostaje
// bez njih, a u razlozima ima RazlogBezProvjere.
func (h *PrognozeHandler) mjerenoZaIzvoz(ctx context.Context, postaje map[string]models.Station,
	izdane []prognoza.Izdana) (map[prognoza.Izvor]map[int64]float64, map[string]string) {
	out, razlozi := map[prognoza.Izvor]map[int64]float64{}, map[string]string{}
	if h.readings == nil || len(izdane) == 0 {
		return out, razlozi
	}
	letve := map[string][2]int64{}
	for _, i := range izdane {
		r, bilo := letve[i.Letva]
		if !bilo {
			r = [2]int64{i.Ciljni, i.Ciljni}
		}
		r[0], r[1] = min(r[0], i.Ciljni), max(r[1], i.Ciljni)
		letve[i.Letva] = r
	}
	for letva, r := range letve {
		st, ima := postaje[letva]
		if !ima {
			continue
		}
		vod, pro, err := h.mjerenoLetve(ctx, st,
			time.Unix(r[0]*3600, 0).Add(-30*time.Minute), time.Unix(r[1]*3600, 0).Add(30*time.Minute))
		if err != nil {
			log.Printf("izvoz izdanja, mjerenja letve %s: %v", letva, err)
			razlozi[letva] = RazlogBezProvjere
			continue
		}
		out[prognoza.Izvor{Letva: letva, Velicina: "vodostaj"}] = vod
		out[prognoza.Izvor{Letva: letva, Velicina: "protok"}] = pro
	}
	return out, razlozi
}

// mjerenoLetve su vodostaj i protok letve po satu od od do do, za mjere
// točnosti. Kriva vrijednost u njih ne smije ući, pa ostaju prazni sati koje
// sito ne uzima ili u njima vidi kvar (mjerenjaIzvoza) i sati koje je noćna
// arhiva izdvojila kao kvar (popis kvarova programa, ručni popis kvarova),
// jer ih živo sito ne vidi. Kad je arhiva izdvojila samo ručno očitanje,
// iz sata ispada samo ono, a dojava uređaja ostaje (nalaz pregleda #1123).
// Isto tako kad je izdvojila samo uređaj, u satu ostaje pouzdano ručno.
// Ručni protok bez vodostaja ulazi kao u lancu, samo u prazan sat, a iz
// sata s izdvojenim ručnim ne ulazi ni on. Kad se sito ili arhiva ne daju
// pročitati, vraća grešku: bolje bez mjerenja nego s kvarom.
func (h *PrognozeHandler) mjerenoLetve(ctx context.Context, st models.Station, od, do time.Time) (vod, pro map[int64]float64, err error) {
	rs, samoProtok, err := h.mjerenjaIzvoza(ctx, st, od, do)
	if err != nil {
		return nil, nil, err
	}
	izdvojeni := map[string][]repository.IzdvojenSat{}
	for _, velicina := range []string{"vodostaj", "protok"} {
		if izdvojeni[velicina], err = h.izdvojeniUArhivi(ctx, st, velicina, od, do); err != nil {
			return nil, nil, err
		}
	}
	svi := slices.Concat(izdvojeni["vodostaj"], izdvojeni["protok"])
	rs = bezRucnihUKvaru(rs, svi)
	vod, pro = poSatu(rs)
	rucniVod, rucniPro := poSatu(slices.DeleteFunc(slices.Clone(rs), func(rd models.Reading) bool { return rd.Source != models.ReadingSourceManual }))
	// kvar vodostaja kvari i protok iz njega; kvar samo protoka ne dira vodostaj
	zamijeniIzdvojene(izdvojeni["vodostaj"], vod, rucniVod)
	zamijeniIzdvojene(izdvojeni["vodostaj"], pro, rucniPro)
	zamijeniIzdvojene(izdvojeni["protok"], pro, rucniPro)
	dodajRucniProtok(vod, pro, bezRucnihUKvaru(samoProtok, svi))
	return vod, pro, nil
}

// bezRucnihUKvaru su očitanja bez ručnih iz sati u kojima je arhiva
// izdvojila ručni niz (arhiva.RucniIzvor). Sat tada uzme dojavu uređaja,
// kao da ručnog nema.
func bezRucnihUKvaru(rs []models.Reading, izdvojeni []repository.IzdvojenSat) []models.Reading {
	sati := map[int64]bool{}
	for _, s := range izdvojeni {
		if arhiva.RucniIzvor(s.Izvor) {
			sati[s.Sat.Unix()/3600] = true
		}
	}
	return slices.DeleteFunc(rs, func(rd models.Reading) bool {
		return rd.Source == models.ReadingSourceManual && sati[rd.MeasuredAt.Round(time.Hour).Unix()/3600]
	})
}

// zamijeniIzdvojene u satima u kojima je arhiva izdvojila niz koji nije
// ručni ostavi samo ručnu vrijednost, a bez nje sat ostaje prazan. Izdvojena
// ručna već je maknuo bezRucnihUKvaru.
func zamijeniIzdvojene(izdvojeni []repository.IzdvojenSat, poSatu, rucna map[int64]float64) {
	for _, s := range izdvojeni {
		if arhiva.RucniIzvor(s.Izvor) {
			continue
		}
		sat := s.Sat.Unix() / 3600
		delete(poSatu, sat)
		if v, ima := rucna[sat]; ima {
			poSatu[sat] = v
		}
	}
}

// poSatu su vodostaj i protok očitanja po punom satu. Satu pripada njemu
// najbliže očitanje, a od dva jednako udaljena ranije, kao u situ
// (prognoza.poSatu). Kad je ono sumnjivo ili rekonstruirano, sat ostaje
// prazan, a ne uzima se drugo očitanje istog sata.
func poSatu(rs []models.Reading) (vod, pro map[int64]float64) {
	vod, pro = map[int64]float64{}, map[int64]float64{}
	kad := map[int64]time.Time{}
	for _, rd := range rs {
		sat := rd.MeasuredAt.Round(time.Hour).Unix() / 3600
		if prije, bilo := kad[sat]; bilo && !blizeSatu(rd.MeasuredAt, prije, sat) {
			continue
		}
		kad[sat] = rd.MeasuredAt
		delete(vod, sat)
		delete(pro, sat)
		if !rd.IsMeasured() {
			continue // sumnjivo ili rekonstruirano nije izmjereno
		}
		if rd.LevelCm != nil {
			vod[sat] = float64(*rd.LevelCm)
		}
		if rd.FlowM3s != nil {
			pro[sat] = *rd.FlowM3s
		}
	}
	return vod, pro
}

// dodajRucniProtok upiše ručni protok bez vodostaja (rucnoZaRacun) po satu,
// samo u sat u kojem nema ni vodostaja ni protoka, kao lanac
// (prognoza.ocitanjaPoSatu): uz uređaj u istom satu istisnuo bi mjerenje.
func dodajRucniProtok(vod, pro map[int64]float64, samoProtok []models.Reading) {
	_, rucni := poSatu(samoProtok)
	for sat, q := range rucni {
		_, imaV := vod[sat]
		if _, imaQ := pro[sat]; !imaV && !imaQ {
			pro[sat] = q
		}
	}
}

// blizeSatu javlja ima li očitanje iz t prednost pred onim iz prije za sat
// (od epohe): bliže je punom satu, ili jednako blizu, a ranije, kao u situ.
// Sat zato ostaje prazan i kad je to ranije očitanje u :30 ili bez
// vrijednosti, a kasnije bi je imalo.
func blizeSatu(t, prije time.Time, sat int64) bool {
	pun := time.Unix(sat*3600, 0)
	d, dPrije := t.Sub(pun).Abs(), prije.Sub(pun).Abs()
	return d < dPrije || d == dPrije && t.Before(prije)
}

// izdvojeniUArhivi su sati letve u kojima je noćna arhiva izdvojila
// vrijednost veličine kao kvar, s izvorom. Bez arhive nijedan, osim kad su
// očitanja letve u tom razdoblju samo u arhivi: tada se ne zna koji su sati
// bili u kvaru, pa vraća grešku.
func (h *PrognozeHandler) izdvojeniUArhivi(ctx context.Context, st models.Station, velicina string, od, do time.Time) ([]repository.IzdvojenSat, error) {
	var arh *repository.ArhivaRepository
	if h.arhiva != nil {
		arh = h.arhiva()
	}
	if arh == nil {
		if repository.ImaZaboravljenih(st.ID.String(), od, do) {
			return nil, repository.ErrArhivaZaboravljenih
		}
		return nil, nil
	}
	return arh.SatiIzdvojeniVelicine(ctx, st.Code, velicina, od, do)
}

// suradnja je rečenica o tome tko model radi i proučava; ide i na stranicu i
// u Excel.
const suradnja = "Model je nastao u neslužbenoj suradnji Tomislava Kraljevića i prof. dr. Nenada Šuvaka " +
	"s Fakulteta primijenjene matematike i informatike Sveučilišta u Osijeku."

// suradnjaVeza je adresa profila profesora, za poveznicu na stranici.
const suradnjaVeza = "https://www.mathos.unios.hr/moj_profil/nenad-suvak/"
