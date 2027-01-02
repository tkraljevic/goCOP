package peers

import (
	"cmp"
	"context"
	"log"
	"time"

	"gocop/internal/sadrzaj"
)

// Sadržaj putuje svojim putem, nakon verzija: čvor u razmjeni kaže koje
// otiske želi, druga strana pošalje ono što od toga ima, a primatelj upiše
// tek što prođe provjeru otiska. Što čvor želi određuje pretplata (razina
// sadržaja po kanalu), a ne pošiljatelj.

// najviseBajtovaPoRazmjeni ograđuje jednu razmjenu; ostatak dođe sljedećom
// (var samo zato da je test smanji)
var najviseBajtovaPoRazmjeni = 48 << 20

// najveciSadrzajUPoruci je najveći pojedini sadržaj koji se šalje. Ograda
// po razmjeni pušta jednu veću stavku samu; ova ne pušta ni nju, jer bi
// kao base64 (×4/3) poruka prešla ono što primatelj prima.
var najveciSadrzajUPoruci = 64 << 20

// najviseSadrzajaPoRazmjeni ograđuje broj stavki po razmjeni
const najviseSadrzajaPoRazmjeni = 200

const (
	kindZelje   = "zelje"   // otisci koje čvor traži
	kindSadrzaj = "sadrzaj" // sadržaji koje čvor daje
)

type zeljeMsg struct {
	Otisci []string `json:"otisci"`
}

type stavkaSadrzaja struct {
	Otisak  string `json:"otisak"`
	Vrsta   string `json:"vrsta"`
	Kanal   string `json:"kanal,omitempty"`
	Bajtova int    `json:"bajtova"`
	Podaci  []byte `json:"podaci"`
}

type sadrzajMsg struct {
	Stavke []stavkaSadrzaja `json:"stavke"`
}

// SetSpremiste daje razmjeni spremište sadržaja; bez njega se sadržaj ne
// razmjenjuje, samo verzije
func (s *Service) SetSpremiste(sp *sadrzaj.Spremiste) {
	s.mu.Lock()
	s.spremiste = sp
	s.mu.Unlock()
}

func (s *Service) spremisteSadrzaja() *sadrzaj.Spremiste {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spremiste
}

// PostaviZadrzavanjeSadrzaja prijavljuje provjeru aplikacije koju OtpustiStare
// pita prije otpuštanja starog primljenog sadržaja; ako provjera za neku vezu
// vrati true ili grešku, sadržaj ostaje na računalu
func (s *Service) PostaviZadrzavanjeSadrzaja(f sadrzaj.TrebaZapisu) {
	s.mu.Lock()
	s.zadrziSadrzaj = f
	s.mu.Unlock()
}

// zadrzavanjeSadrzaja vraća prijavljenu provjeru zadržavanja sadržaja
func (s *Service) zadrzavanjeSadrzaja() sadrzaj.TrebaZapisu {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.zadrziSadrzaj
}

// zeljeniOtisci slaže što ovaj čvor traži od drugoga: željeni sadržaji koje
// pretplata pokriva na svojoj razini, do ograde po razmjeni. Želje koje
// pretplata ne pokriva preskaču se prije ograde od 200 stavki: ostaju na
// popisu za dohvat, ali ne zauzimaju mjesta željenima iza sebe.
func (s *Service) zeljeniOtisci(ctx context.Context, w Wants) []string {
	zelje, _ := s.zeljeniSBajtovima(ctx, w)
	return otisciZelja(zelje)
}

// otisciZelja su otisci želja, istim redom; bez ijedne nil
func otisciZelja(zelje []sadrzaj.Zelja) []string {
	var out []string
	for _, z := range zelje {
		out = append(out, z.Otisak)
	}
	return out
}

// poOtisku su želje po otisku
func poOtisku(zelje []sadrzaj.Zelja) map[string]sadrzaj.Zelja {
	out := make(map[string]sadrzaj.Zelja, len(zelje))
	for _, z := range zelje {
		out[z.Otisak] = z
	}
	return out
}

// zeljeniSBajtovima su želje koje zeljeniOtisci traži, uz zbroj bajtova
// traženoga, od kojeg dodatni korak dobije ostatak ograde (mojeZelje)
func (s *Service) zeljeniSBajtovima(ctx context.Context, w Wants) ([]sadrzaj.Zelja, int) {
	sp := s.spremisteSadrzaja()
	if sp == nil {
		return nil, 0
	}
	zeli := s.zeliSadrzajZa(ctx, w)
	zelje, err := sp.ZeljeniKoje(ctx, najviseSadrzajaPoRazmjeni, func(z sadrzaj.Zelja) bool {
		return zeli(z.Kanal, z.Vrsta)
	})
	if err != nil {
		return nil, 0
	}
	var out []sadrzaj.Zelja
	var ukupno int
	for _, z := range zelje {
		if ukupno+z.Bajtova > najviseBajtovaPoRazmjeni && len(out) > 0 {
			break
		}
		ukupno += z.Bajtova
		out = append(out, z)
		_ = sp.Trazeno(ctx, z.Otisak) // neuspjeh samo ne pomakne želju na kraj reda
	}
	return out, ukupno
}

// trazeniSadrzaji su od primljenih stavki one koje je ovaj razgovor tražio
// (mojiSadrzaji), svaka jednom i s bajtovima kako ih stavka najavi. Vrsta je
// iz vlastite želje, a od pošiljatelja samo kad je želja nema; kanal
// spremište uzme iz vlastite želje (primiSadrzaj). Ostalo se odbaci, uz
// jedan redak u dnevniku po razgovoru.
func (r *razgovorSCvorom) trazeniSadrzaji(stavke []stavkaSadrzaja) []stavkaSadrzaja {
	var out []stavkaSadrzaja
	for _, st := range stavke {
		z, trazen := r.mojiSadrzaji[st.Otisak]
		if !trazen || st.Bajtova != len(st.Podaci) {
			continue
		}
		delete(r.mojiSadrzaji, st.Otisak)
		st.Vrsta = cmp.Or(z.Vrsta, st.Vrsta)
		out = append(out, st)
	}
	if odbaceno := len(stavke) - len(out); odbaceno > 0 {
		log.Printf("sinkronizacija: odbačeno primljenih sadržaja koji nisu traženi ili ne odgovaraju najavi: %d", odbaceno)
	}
	return out
}

// sadrzajZa slaže odgovor: od traženih otisaka ono što ovaj čvor drži i
// što druga strana po svojim pretplatama smije dobiti
func (s *Service) sadrzajZa(ctx context.Context, otisci []string, njihovi *Wants) []stavkaSadrzaja {
	sp := s.spremisteSadrzaja()
	if sp == nil || len(otisci) == 0 {
		return nil
	}
	smije := s.wantsFunc(ctx, njihovi)
	var out []stavkaSadrzaja
	var ukupno int
	for _, o := range otisci {
		if len(out) >= najviseSadrzajaPoRazmjeni {
			break
		}
		b, vrsta, kanal, err := sp.CitajSKanalom(ctx, o)
		if err != nil {
			continue
		}
		kanal, dopusteno := s.kanalZaSlanje(ctx, sp, o, kanal, smije)
		if !dopusteno {
			continue
		}
		// pojedini sadržaj prelazi ogradu po razmjeni sam, ali ovaj bi kao
		// base64 prešao i ogradu poruke na primatelju — ne šalje se nikad
		if len(b) > najveciSadrzajUPoruci {
			log.Printf("sinkronizacija: sadržaj %.12s (%d MB) je prevelik za razmjenu i ne šalje se", o, len(b)>>20)
			continue
		}
		if ukupno+len(b) > najviseBajtovaPoRazmjeni && len(out) > 0 {
			break
		}
		ukupno += len(b)
		out = append(out, stavkaSadrzaja{Otisak: o, Vrsta: vrsta, Kanal: kanal, Bajtova: len(b), Podaci: b})
	}
	return out
}

// entitetiIzvornika su nazivi entiteta izvornika u knjizi verzija za vlasnike
// koji u sadrzaj_veze stoje pod svojim nazivom entiteta.
var entitetiIzvornika = map[string]string{
	"prijave":              "prijave_izvornici",
	"journals":             "journal_izvornici",
	"vodocuvarski_listovi": "vodocuvarski_izvornici",
	"akti":                 "akti_izvornici",
}

// kanalZaSlanje provjerava smije li druga strana dobiti sadržaj: po kanalu
// upisanom uz datoteku ili po kanalu nekog zapisa uz koji je sadržaj vezan.
func (s *Service) kanalZaSlanje(ctx context.Context, sp *sadrzaj.Spremiste, otisak, kanal string, smije func(string) bool) (string, bool) {
	if smije == nil || kanal == "" || smije(kanal) {
		return kanal, true
	}
	return s.kanalIzVeza(ctx, sp, otisak, smije)
}

// kanalIzVeza traži među zapisima uz koje je sadržaj vezan kanal koji druga
// strana prati.
func (s *Service) kanalIzVeza(ctx context.Context, sp *sadrzaj.Spremiste, otisak string, smije func(string) bool) (string, bool) {
	veze, err := sp.ZapisiSadrzaja(ctx, otisak)
	if err != nil {
		log.Printf("sinkronizacija: čitanje veza sadržaja %.12s: %v", otisak, err)
		return "", false
	}
	for _, v := range veze {
		if k, ok := s.kanalVezeZaSlanje(ctx, v[0], v[1], smije); ok {
			return k, true
		}
	}
	return "", false
}

// kanalVezeZaSlanje vraća kanal vezanog zapisa iz knjige verzija koji druga
// strana prati. Kazalo paketa arhive stoji u zajedničkom kanalu, pa njegov
// redak u knjizi ne otvara pristup bajtovima paketa.
func (s *Service) kanalVezeZaSlanje(ctx context.Context, entitet, entitetID string, smije func(string) bool) (string, bool) {
	if entitet == "arhiva_paket" {
		return "", false
	}
	if k, ok := s.kanalEntitetaZaSlanje(ctx, entitet, entitetID, smije); ok {
		return k, true
	}
	if izv, ima := entitetiIzvornika[entitet]; ima {
		return s.kanalEntitetaZaSlanje(ctx, izv, entitetID, smije)
	}
	return "", false
}

// kanalEntitetaZaSlanje čita kanale verzija jednog zapisa iz knjige i vraća
// prvi koji druga strana prati.
func (s *Service) kanalEntitetaZaSlanje(ctx context.Context, entitet, entitetID string, smije func(string) bool) (string, bool) {
	kanali, err := s.kanaliZapisa(ctx, entitet, entitetID)
	if err != nil {
		log.Printf("sinkronizacija: čitanje kanala zapisa %s/%s: %v", entitet, entitetID, err)
		return "", false
	}
	for _, k := range kanali {
		if smije(k) {
			return k, true
		}
	}
	return "", false
}

// kanaliZapisa vraća kanale svih verzija jednog zapisa iz knjige po kazalu
// idx_versions_entity, od najnovije verzije prema starijima.
func (s *Service) kanaliZapisa(ctx context.Context, entitet, entitetID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT channel FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC`,
		entitet, entitetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var kanali []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		kanali = append(kanali, k)
	}
	return kanali, rows.Err()
}

// primiSadrzaj upisuje primljene sadržaje; što ne prođe otisak, ne ulazi.
// Upisuje se bez veze: zapis koji sadržaj spominje vezao ga je već pri
// primjeni verzije, a kanal spremište uzme iz vlastite želje.
func (s *Service) primiSadrzaj(ctx context.Context, od string, stavke []stavkaSadrzaja) int {
	sp := s.spremisteSadrzaja()
	if sp == nil {
		return 0
	}
	n := 0
	for _, st := range stavke {
		if err := sp.UpisiProvjereno(ctx, st.Otisak, st.Vrsta, st.Podaci, "cvor:"+od); err != nil {
			log.Printf("sinkronizacija: sadržaj %.12s od %s odbijen: %v", st.Otisak, od, err)
			continue
		}
		n++
	}
	return n
}

// OtpustiStare miče s računala primljene sadržaje kojima je po pretplati
// istekao rok držanja; zapisi ostaju, sadržaj se može opet dohvatiti.
// Vlastiti sadržaj se ne dira. Vraća koliko je otpušteno i bajtova.
func (s *Service) OtpustiStare(ctx context.Context) (int, int64, error) {
	sp := s.spremisteSadrzaja()
	if sp == nil {
		return 0, 0, nil
	}
	w, err := s.CurrentWants(ctx)
	if err != nil {
		return 0, 0, err
	}
	// najkraći rok među pravilima određuje najdalji datum koji nas zanima
	najkraci, rokZa := s.rokoviZa(ctx, w)
	if najkraci == 0 {
		return 0, 0, nil
	}
	sad := time.Now()
	primljeni, err := sp.PrimljeniPrije(ctx, sad.AddDate(0, 0, -najkraci))
	if err != nil {
		return 0, 0, err
	}
	zadrzi := s.zadrzavanjeSadrzaja()
	var n int
	var bajtova int64
	for _, p := range primljeni {
		if !smijeOtpustiti(ctx, sp, p, sad, rokZa, zadrzi) {
			continue
		}
		if err := sp.Otpusti(ctx, p.Otisak); err != nil {
			continue
		}
		n++
		bajtova += int64(p.Bajtova)
	}
	return n, bajtova, nil
}

// smijeOtpustiti javlja je li primljenom sadržaju istekao rok i ne drži li ga
// nijedan zapis za koji je aplikacija prijavila zadržavanje; kad provjera ne
// uspije, sadržaj ostaje na računalu
func smijeOtpustiti(ctx context.Context, sp *sadrzaj.Spremiste, p sadrzaj.Primljen, sad time.Time, rokZa func(string) int, zadrzi sadrzaj.TrebaZapisu) bool {
	dana := rokZa(p.Kanal)
	if dana == 0 || p.Primljeno.After(sad.AddDate(0, 0, -dana)) {
		return false
	}
	if zadrzi == nil {
		return true
	}
	cuvaj, err := sp.TrebaLiZapisu(ctx, p.Otisak, zadrzi)
	if err != nil {
		log.Printf("sinkronizacija: provjera zadržavanja sadržaja %.12s nije uspjela, ostaje na računalu: %v", p.Otisak, err)
		return false
	}
	return !cuvaj
}
