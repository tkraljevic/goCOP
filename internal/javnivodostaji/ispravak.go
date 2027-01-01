package javnivodostaji

// Ispravak telemetrije po ručnom očitanju (Odluke (21. 11. 2026.)).
//
// Mjerni uređaj zna odlutati, pa pokazuje i nekoliko desetaka centimetara više
// ili manje nego što mjeritelj očita na letvi. Ručno očitanje je mjerodavno, pa
// se preuzeta očitanja ispravljaju za razliku između ručnog očitanja i
// vrijednosti mjernog uređaja u istom trenutku.
//
// Pravila:
//   - razlika unutar točnosti izvora (models.TocnostTelemetrije) ne ispravlja se;
//   - ispravak počinje tek kad veću razliku potvrde dva uzastopna ručna
//     očitanja koja se slažu (models.SlicanIspravak), pa jedna tipkarska greška
//     ne pomiče telemetriju;
//   - ručno očitanje koje se slaže s mjernim uređajem odmah ukida ispravak;
//   - nakon ispada mjernog uređaja (između dva preuzeta očitanja više od
//     models.IspadUredjajaSati sati) ispravak od prije ispada nije potvrda:
//     prvo ručno očitanje poslije ispada odmah postavlja novi ispravak
//     (Odluke (9. 12. 2026.)). Do tog ručnog vrijedi ispravak od prije
//     ispada, a novi vrijedi i za očitanja od kraja ispada do ručnog, najviše
//     rasponIspravka unatrag: uređaj se poslije ispada ne mijenja dok ga
//     mjeritelj ne očita (Odluke (19. 12. 2026.)). Kad je od prethodnog
//     ručnog bilo više rupa, novi vrijedi od prve, pa i za sate između
//     rupa, bez obzira na to za koju rupu računalo ima dokaz. Ispad se broji samo kad
//     je ovo računalo za vrijeme rupe uspješno preuzimalo letvu, a izvor
//     nije dao ništa novo (models.StanjeRupe); računalo koje je tada bilo
//     ugašeno računa po starom pravilu dok ne stigne drugo ručno očitanje, a
//     već upisana očitanja od rupe nadalje ne prepravlja (odsječak je
//     nesiguran), da dva računala s različitim saznanjem ne vraćaju jedno
//     drugome isti zapis;
//   - ispravak vrijedi do sljedećeg ručnog očitanja, koliko god ga dugo nema;
//   - ručno očitanje koje se obriše, promijeni ili označi nepouzdanim računa
//     se kao da ga nije bilo: ispravak koji je postavilo skida se i s već
//     upisanih očitanja poslije njega (zaUpisana), a kad je pred njim bila
//     rupa u javljanju, i s onih od te rupe (ispravak_pocetak.go);
//   - uz ispravljeno očitanje ostaje vrijednost mjernog uređaja (SirovoCm);
//   - protok uz ispravljeni vodostaj računa goCOP svojom krivuljom, a protok
//     izvora ostaje u bilješci (Odluke (5. 12. 2026.),
//     models.ProtokOcitanja.UzVodostaj);
//   - razlika veća od models.NajveciIspravak nije odstupanje nego kvar uređaja,
//     pa se ne ispravlja: jedno takvo ručno očitanje ne mijenja ništa, a kad
//     isto kaže i prethodno, ispravak koji je vrijedio prestaje;
//   - ispravak se ne izvodi iz vrijednosti uređaja koja je odbačena (izvan
//     raspona, skok) ili je iznad gornje granice letve (zaIspravak);
//   - ručno očitanje za vrijeme kvara uređaja ne daje ispravak, jer razlika
//     tada govori o kvaru, a ne o odstupanju (ispravak_kvar.go). Kvar pritom
//     nije ispad: poslije njega opet trebaju dva ručna očitanja, a do njih
//     vrijedi ispravak od prije kvara.
//
// Ispravljaju se samo retci izvora s kojeg se letva preuzima; ono što je čovjek
// upisao ili zalijepio ostaje kakvo jest.
//
// Letva s umjerenjem mjernog uređaja (Station.Umjeri, Odluke (23. 11. 2026.))
// najprije se preračuna s uređaja na letvu, pa se ispravak po ručnom računa od
// preračunate vrijednosti; SirovoCm i tada nosi vrijednost uređaja.

import (
	"context"
	"slices"
	"time"

	"gocop/internal/models"
)

const (
	// rasponIspravka je koliko se unatrag gledaju ručna očitanja. Dva koja se
	// potvrđuju moraju biti unutar tog raspona, razmaknuta najviše toliko.
	rasponIspravka = 10 * 24 * time.Hour
	// uzRedak i uzUpisano su koliko daleko od ručnog očitanja smije biti
	// vrijednost mjernog uređaja s kojom se uspoređuje: redak s izvora i
	// očitanje koje je već upisano.
	uzRedak   = 30 * time.Minute
	uzUpisano = 90 * time.Minute
)

// odsjecakIspravka je ispravak koji vrijedi za očitanja poslije trenutka od.
type odsjecakIspravka struct {
	od    time.Time
	pomak int
	// nesigurno: ispravak je po starom pravilu samo zato što ovo računalo ne
	// zna je li prije ručnog bio ispad uređaja (models.RupaNepoznata).
	// Računalo koje to zna može imati drukčiji, pa se već upisana očitanja
	// u tom odsječku ne prepravljaju (zaUpisana).
	nesigurno bool
	// iznova, samo u prvom odsječku: od kada plan računa ispravak iznova
	// (odKadaIznova). Bez ručnih u rasponu je nulto vrijeme.
	iznova time.Time
}

// planIspravka su odsječci redom vremena; prvi je ispravak koji je vrijedio
// prije prvog ručnog očitanja u rasponu.
type planIspravka []odsjecakIspravka

// pomakU je ispravak za očitanje u trenutku t.
func (p planIspravka) pomakU(t time.Time) int { return p.odsjecakU(t).pomak }

// odsjecakU je odsječak plana koji vrijedi u trenutku t: zadnji koji počinje
// prije njega.
func (p planIspravka) odsjecakU(t time.Time) odsjecakIspravka {
	var out odsjecakIspravka
	for _, o := range p {
		if !o.od.Before(t) {
			break
		}
		out = o
	}
	return out
}

// ispraviPoRucnom ispravlja retke izvora po ručnim očitanjima letve i
// usklađuje preuzeta očitanja koja su već upisana.
func (u *Uvoznik) ispraviPoRucnom(ctx context.Context, st *models.Station, podrijetlo string, redci []Redak) error {
	od, do, ima := rasponRedaka(redci)
	if !ima {
		return nil
	}
	if err := u.vratiUpisano(ctx, st); err != nil {
		return err
	}
	pocetak := od.Add(-rasponIspravka)
	z, err := u.zaRacunIspravka(ctx, st, podrijetlo, pocetak, do.Add(time.Minute))
	if err != nil {
		return err
	}
	umjeriRetke(st, redci)
	// Plan se slaže samo iz valjanih vrijednosti uređaja, a ispravlja sve
	// retke izvora; upisano očitanje s vrijednošću uređaja iznad granice
	// letve ostaje kakvo jest.
	granica := u.granicaZa(ctx, st.Code).Najvise()
	slozi := func(p ulazPlana) (planIspravka, []models.UpisanoOcitanje) {
		valjani, sva := zaIspravak(st, redci, p.upisana, z.odbaceni, granica)
		upisana := izvanKvara(p.kvar, sva, valjani, podrijetlo, st.Umjeri)
		return sloziPlanIspravka(upisana, valjani, podrijetlo, p.pocetak, st.Umjeri, z.preuzimanja), upisana
	}
	plan, upisana := slozi(z.ulazPlana)
	for i := range redci {
		ispraviRedak(&redci[i], plan.pomakU(redci[i].Kad))
	}
	return u.uskladiUpisana(ctx, st, podrijetlo, z, plan, upisana, slozi)
}

// uskladiUpisana usklađuje već upisana preuzeta očitanja s planom. Računalo
// bez arhive ne može provjeriti kvar mjernog uređaja, pa već upisane sate ne
// mijenja; kad je program prepoznao kvar, mijenjaju se samo sati u kojima bi
// i račun bez prepoznatog kvara dao isti ispravak (istoKao).
func (u *Uvoznik) uskladiUpisana(ctx context.Context, st *models.Station, podrijetlo string, z ulazIspravka,
	plan planIspravka, upisana []models.UpisanoOcitanje, slozi func(ulazPlana) (planIspravka, []models.UpisanoOcitanje)) error {
	if u.nemaArhive() {
		return nil
	}
	if z.bezPrepoznatih != nil {
		drugi, _ := slozi(*z.bezPrepoznatih)
		upisana = plan.istoKao(drugi, upisana)
	}
	promjene := plan.zaUpisana(upisana, podrijetlo, st.Umjerenje())
	if len(promjene) == 0 {
		return nil
	}
	u.Zapisnik("javni vodostaji: %s: ispravak po ručnom očitanju sada je %+d cm, usklađeno %d upisanih očitanja",
		st.Name, plan[len(plan)-1].pomak, len(promjene))
	return u.Spremiste.Ispravi(ctx, promjene, u.krivuljeLetve(ctx, st))
}

// nemaArhive javlja da ovo računalo nema arhivu vodostaja, pa ne može
// pouzdano provjeriti kvar mjernog uređaja.
func (u *Uvoznik) nemaArhive() bool { return u.ImaArhivu != nil && !u.ImaArhivu() }

// vratiUpisano vraća letvi vodostaje koje je upisao čovjek, a prepisalo ih je
// drugo računalo prije nego što je izmjenu primilo (Odluke (23. 12. 2026.)).
func (u *Uvoznik) vratiUpisano(ctx context.Context, st *models.Station) error {
	n, err := u.Spremiste.VratiUpisano(ctx, st.ID.String())
	if n > 0 {
		u.Zapisnik("javni vodostaji: %s: vraćen vodostaj koji je upisao čovjek, a program ga je prepisao, očitanja: %d", st.Name, n)
	}
	return err
}

// zaIspravak ostavlja od redaka izvora (već umjerenih) i upisanih očitanja
// ona iz čije se vrijednosti uređaja smije izvoditi ispravak. Otpadaju retci
// bez vodostaja, s vodostajem izvan raspona ili iznad gornje granice letve
// (granica) i oni za trenutke u kojima je letvi vodostaj već odbačen
// (odbaceni), te upisana preuzeta očitanja kojima je vrijednost uređaja iznad
// granice. Ručna očitanja koja stignu ostaju sva; nepouzdana ručna ovamo
// ne stižu, jer ih spremište ne vraća (JavniSpremiste.Vodostaji).
func zaIspravak(st *models.Station, redci []Redak, upisana []models.UpisanoOcitanje, odbaceni map[int64]bool, granica float64) ([]Redak, []models.UpisanoOcitanje) {
	valjani := make([]Redak, 0, len(redci))
	for _, r := range redci {
		if r.LevelCm != nil && models.VodostajURasponu(float64(*r.LevelCm), st.KotaNM) && float64(*r.LevelCm) <= granica && !odbaceni[r.Kad.Unix()] {
			valjani = append(valjani, r)
		}
	}
	valjana := make([]models.UpisanoOcitanje, 0, len(upisana))
	for _, o := range upisana {
		if o.Rucno || float64(st.Umjeri(o.Sirovo())) <= granica {
			valjana = append(valjana, o)
		}
	}
	return valjani, valjana
}

// rasponRedaka je vrijeme prvog i zadnjeg retka s vodostajem.
func rasponRedaka(redci []Redak) (od, do time.Time, ima bool) {
	for _, r := range redci {
		if r.LevelCm == nil {
			continue
		}
		if !ima || r.Kad.Before(od) {
			od = r.Kad
		}
		if !ima || r.Kad.After(do) {
			do = r.Kad
		}
		ima = true
	}
	return od, do, ima
}

// umjeriRetke preračunava retke izvora s mjernog uređaja na letvu, kad letva
// ima umjerenje; vrijednost uređaja ostaje u SirovoCm.
func umjeriRetke(st *models.Station, redci []Redak) {
	if !st.ImaUmjerenje() {
		return
	}
	for i := range redci {
		r := &redci[i]
		if r.LevelCm == nil {
			continue
		}
		uredjaj := *r.LevelCm
		r.SirovoCm, r.LevelCm = &uredjaj, intPtr(st.Umjeri(uredjaj))
	}
}

// ispraviRedak upisuje ispravljeni vodostaj i čuva vrijednost mjernog uređaja.
// Redak koji je već umjeren zadržava vrijednost uređaja koju ima.
func ispraviRedak(r *Redak, pomak int) {
	if r.LevelCm == nil || pomak == 0 {
		return
	}
	if r.SirovoCm == nil {
		sirovo := *r.LevelCm
		r.SirovoCm = &sirovo
	}
	r.LevelCm = intPtr(*r.LevelCm + pomak)
	r.Ispravak = pomak
}

// sloziPlanIspravka prolazi ručna očitanja redom i odlučuje koji ispravak
// vrijedi iza svakoga. Ručno prije početka raspona (pocetak) ne mijenja plan,
// nego samo može potvrditi prvo u rasponu, kao dok je i samo bilo u rasponu;
// inače bi potvrđeni ispravak nestao čim prvo od dva potvrdna ispadne iz
// raspona. Dva ručna razmaknuta više od rasponIspravka ne potvrđuju se.
// umjeri preračunava vrijednost uređaja na letvu.
func sloziPlanIspravka(upisana []models.UpisanoOcitanje, redci []Redak, podrijetlo string, pocetak time.Time, umjeri func(int) int,
	preuzimanja []models.Preuzimanje) planIspravka {
	rucna, preuzeta := razvrstajUpisana(upisana, podrijetlo)
	prvo := prvoURasponu(rucna, pocetak)
	uredjaj := vremenaUredjaja(redci, upisana, podrijetlo)
	od, _ := odKadaIznova(upisana, rucna[:prvo], uredjaj)
	plan := planIspravka{{pomak: pocetniIspravak(od, prijeKvara(preuzeta, rucna[:prvo]), umjeri), iznova: od}}
	var prethodna *int
	var prethodnaKad time.Time
	for i, r := range rucna {
		sirovo, uredjajKad, ima := sirovoUKad(r.Kad, redci, preuzeta, umjeri)
		if !ima {
			continue
		}
		razlika := r.Cm - sirovo
		if r.Kad.Sub(prethodnaKad) > rasponIspravka {
			prethodna = nil
		}
		if i >= prvo {
			// ispad se broji do vrijednosti uređaja s kojom se ručno
			// uspoređuje, i kad je uređaj proradio tek iza ručnog
			rupa, pocetakRupe := stanjeIzmedju(uredjaj, prethodnaKad, kasnije(r.Kad, uredjajKad), preuzimanja)
			plan = plan.poslijeRucnog(r.Kad, razlika, prethodna, rupa, pocetakRupe)
		}
		prethodna, prethodnaKad = &razlika, r.Kad
	}
	return plan
}

// poslijeRucnog dodaje planu ono što vrijedi poslije ručnog očitanja u
// trenutku kad, s razlikom prema mjernom uređaju. rupa i pocetakRupe su ono
// što ovo računalo zna o rupama u javljanju uređaja od prethodnog ručnog
// (stanjeIzmedju). Poslije dokazanog ispada novi ispravak vrijedi od
// početka ispada, pa i za očitanja od kraja ispada do ručnog, a najviše
// rasponIspravka unatrag. Kad se ne zna je li rupa bila ispad, a računalo
// koje to zna ispravilo bi ta očitanja drukčije, ona postaju nesigurna:
// ovo računalo ih ne prepravlja (zaUpisana).
func (p planIspravka) poslijeRucnog(kad time.Time, razlika int, prethodna *int, rupa models.Rupa, pocetakRupe time.Time) planIspravka {
	zadnji := p[len(p)-1]
	novi, nesigurno := odlukaRucnog(razlika, zadnji.pomak, prethodna, rupa, zadnji.nesigurno)
	od, unatrag := kad, kasnije(kasnije(pocetakRupe, kad.Add(-rasponIspravka)), zadnji.od)
	switch {
	case rupa == models.RupaIspad:
		od = unatrag
	case rupa == models.RupaNepoznata && poIspadu(razlika, novi) != zadnji.pomak:
		p = append(p, odsjecakIspravka{od: unatrag, pomak: zadnji.pomak, nesigurno: true})
	}
	if zadnji = p[len(p)-1]; novi != zadnji.pomak || nesigurno != zadnji.nesigurno {
		p = append(p, odsjecakIspravka{od: od, pomak: novi, nesigurno: nesigurno})
	}
	return p
}

// noviIspravak je ispravak koji vrijedi nakon ručnog očitanja s razlikom
// prema mjernom uređaju: nula kad se slažu, razlika kad je potvrđuje ispravak
// koji već vrijedi ili prethodno ručno očitanje, a inače ostaje dotadašnji.
// Razlika veća od models.NajveciIspravak je kvar uređaja i nikad ne postaje
// ispravak: prva ne mijenja ništa (može biti i tipkarska greška), a kad je i
// prethodna bila tolika, ispravak prestaje.
func noviIspravak(razlika, vrijedi int, prethodna *int) int {
	switch {
	case aps(razlika) <= models.TocnostTelemetrije:
		return 0
	case aps(razlika) > models.NajveciIspravak:
		if prethodna != nil && aps(*prethodna) > models.NajveciIspravak {
			return 0
		}
		return vrijedi
	case vrijedi != 0 && aps(razlika-vrijedi) <= models.SlicanIspravak:
		return razlika
	case prethodna != nil && aps(*prethodna) > models.TocnostTelemetrije && aps(razlika-*prethodna) <= models.SlicanIspravak:
		return razlika
	}
	return vrijedi
}

// kasnije je kasniji od dva trenutka.
func kasnije(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// poIspadu je ispravak nakon prvog ručnog očitanja poslije ispada mjernog
// uređaja: razlika odmah, bez potvrde, kad je veća od točnosti i nije kvar
// (models.NajveciIspravak); inače ono što kaže noviIspravak.
func poIspadu(razlika, novi int) int {
	if a := aps(razlika); a > models.TocnostTelemetrije && a <= models.NajveciIspravak {
		return razlika
	}
	return novi
}

// vremenaUredjaja su trenuci u kojima je mjerni uređaj javio vodostaj, redom
// vremena: retci izvora i već upisana preuzeta očitanja, i ona kojima je
// vodostaj poslije promijenio čovjek. Spremište daje sva preuzeta od zadnjeg
// ručnog prije početka raspona (Spremiste.Vodostaji), pa se vidi i ispad koji
// je završio prije početka raspona.
func vremenaUredjaja(redci []Redak, upisana []models.UpisanoOcitanje, podrijetlo string) []time.Time {
	out := make([]time.Time, 0, len(redci)+len(upisana))
	for _, r := range redci {
		if r.LevelCm != nil {
			out = append(out, r.Kad)
		}
	}
	for _, o := range upisana {
		if !o.Rucno && o.Podrijetlo == podrijetlo {
			out = append(out, o.Kad)
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return slices.CompactFunc(out, time.Time.Equal)
}

// stanjeIzmedju je što ovo računalo zna o rupama u javljanju mjernog uređaja
// (vremena) koje završavaju poslije trenutka od, a najkasnije u do: ispad
// kad je ijedna dokazani ispad, nepoznato kad za ijednu ne zna, a inače da
// je uređaj radio (i kad rupe nema). Uz to vraća početak prve duge rupe,
// bez obzira na to za koju rupu ovo računalo ima dokaz. Računala s dokazom
// za različite rupe tako računaju od iste rupe i jedno drugome ne vraćaju
// zapis, a sati između rupa dobiju novi ispravak (Odluke (19. 12. 2026.)).
func stanjeIzmedju(vremena []time.Time, od, do time.Time, preuzimanja []models.Preuzimanje) (models.Rupa, time.Time) {
	stanje, pocetak := models.RupaUredjajRadio, time.Time{}
	ispad := false
	for i := 1; i < len(vremena); i++ {
		a, b := vremena[i-1], vremena[i]
		if !dugaRupa(a, b, od, do) {
			continue
		}
		if pocetak.IsZero() {
			pocetak = a
		}
		switch models.StanjeRupe(a, b, preuzimanja) {
		case models.RupaIspad:
			ispad = true
		case models.RupaNepoznata:
			stanje = models.RupaNepoznata
		}
	}
	if ispad {
		return models.RupaIspad, pocetak
	}
	return stanje, pocetak
}

// dugaRupa javlja je li razmak od a do b dulji od models.IspadUredjajaSati
// sati i završava li poslije trenutka od, a najkasnije u do.
func dugaRupa(a, b, od, do time.Time) bool {
	return b.After(od) && !b.After(do) && b.Sub(a) > models.IspadUredjajaSati*time.Hour
}

// odlukaRucnog je ispravak poslije ručnog očitanja s razlikom prema uređaju i
// je li ta odluka nesigurna. Uz dokazani ispad vrijedi poIspadu. Kad se ne
// zna je li bio ispad, a pravilo o ispadu dalo bi drukčije, vrijedi staro
// pravilo, ali nesigurno. Nesigurnost prestaje odlukom koja ne ovisi o
// dotadašnjem ispravku, pa je ista na svakom računalu.
func odlukaRucnog(razlika, vrijedi int, prethodna *int, rupa models.Rupa, nesigurno bool) (int, bool) {
	novi := noviIspravak(razlika, vrijedi, prethodna)
	sigurna := neovisnaOdluka(razlika, prethodna)
	switch rupa {
	case models.RupaIspad:
		odmah := poIspadu(razlika, novi)
		return odmah, nesigurno && !sigurna && odmah != razlika
	case models.RupaNepoznata:
		if poIspadu(razlika, novi) != novi {
			return novi, true
		}
	}
	return novi, nesigurno && !sigurna
}

// neovisnaOdluka javlja da noviIspravak za ovu razliku ne ovisi o ispravku
// koji je vrijedio: razlika unutar točnosti, kvar koji potvrđuje prethodno
// ručno ili razlika koju prethodno ručno potvrđuje.
func neovisnaOdluka(razlika int, prethodna *int) bool {
	a := aps(razlika)
	switch {
	case a <= models.TocnostTelemetrije:
		return true
	case prethodna == nil:
		return false
	case a > models.NajveciIspravak:
		return aps(*prethodna) > models.NajveciIspravak
	}
	return aps(*prethodna) > models.TocnostTelemetrije && aps(razlika-*prethodna) <= models.SlicanIspravak
}

func aps(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// razvrstajUpisana dijeli upisana očitanja na ručna koja vrijede i na
// preuzeta s ovog izvora, oboje redom vremena. Preuzeto kojem je vodostaj
// upisao čovjek (UpisanoOcitanje.Zamijenjeno) nije ni jedno ni drugo: ne nosi
// ispravak, nije vrijednost uređaja i ne usklađuje se s planom.
func razvrstajUpisana(upisana []models.UpisanoOcitanje, podrijetlo string) (rucna, preuzeta []models.UpisanoOcitanje) {
	for _, o := range upisana {
		switch {
		case vrijediRucno(o):
			rucna = append(rucna, o)
		case o.Podrijetlo == podrijetlo && !o.Zamijenjeno:
			preuzeta = append(preuzeta, o)
		}
	}
	poVremenu := func(a, b models.UpisanoOcitanje) int { return a.Kad.Compare(b.Kad) }
	slices.SortStableFunc(rucna, poVremenu)
	slices.SortStableFunc(preuzeta, poVremenu)
	return rucna, preuzeta
}

// pocetniIspravak je ispravak zadnjeg preuzetog očitanja prije trenutka od
// kojeg plan računa iznova (prvo, odKadaIznova); bez ručnih, zadnjeg
// preuzetog uopće. Tako ispravak nadživi raspon.
// Očitanje bez vrijednosti uređaja upisano je kakvo ga je izvor dao, prije
// umjerenja, pa ne nosi nikakav ispravak. Ispravak veći od
// models.NajveciIspravak (upisan prije te granice) ne prenosi se dalje.
func pocetniIspravak(prvo time.Time, preuzeta []models.UpisanoOcitanje, umjeri func(int) int) int {
	pomak := 0
	for _, o := range preuzeta {
		if !prvo.IsZero() && !o.Kad.Before(prvo) {
			break
		}
		pomak = 0
		if o.SirovoCm != nil {
			pomak = o.Cm - umjeri(*o.SirovoCm)
		}
	}
	if aps(pomak) > models.NajveciIspravak {
		return 0
	}
	return pomak
}

// sirovoU je vrijednost mjernog uređaja u trenutku ručnog očitanja,
// preračunata na letvu (sirovoUKad).
func sirovoU(t time.Time, redci []Redak, preuzeta []models.UpisanoOcitanje, umjeri func(int) int) (int, bool) {
	v, _, ima := sirovoUKad(t, redci, preuzeta, umjeri)
	return v, ima
}

// sirovoUKad je vrijednost mjernog uređaja u trenutku ručnog očitanja,
// preračunata na letvu, i kad ju je uređaj javio: najbliži redak izvora
// (već umjeren), a kad ga nema, najbliže već upisano preuzeto očitanje.
func sirovoUKad(t time.Time, redci []Redak, preuzeta []models.UpisanoOcitanje, umjeri func(int) int) (int, time.Time, bool) {
	najblize, vrijednost, kad, ima := uzRedak+1, 0, time.Time{}, false
	for _, r := range redci {
		if d := r.Kad.Sub(t).Abs(); r.LevelCm != nil && d < najblize {
			najblize, vrijednost, kad, ima = d, *r.LevelCm, r.Kad, true
		}
	}
	if ima {
		return vrijednost, kad, true
	}
	najblize = uzUpisano + 1
	for _, o := range preuzeta {
		if d := o.Kad.Sub(t).Abs(); d < najblize {
			najblize, vrijednost, kad, ima = d, umjeri(o.Sirovo()), o.Kad, true
		}
	}
	return vrijednost, kad, ima
}

// uskladiOd je od kada se već upisana očitanja usklađuju s planom: od kada
// plan računa iznova, a poslije dokazanog ispada i od početka ispada. Nulto
// vrijeme kad ručnog nema.
func (p planIspravka) uskladiOd() time.Time {
	od := p[0].iznova
	if len(p) > 1 && p[1].od.Before(od) {
		od = p[1].od
	}
	return od
}

// uskladjuje javlja usklađuje li se s planom očitanje upisano za trenutak t:
// ono poslije uskladiOd. U nesigurnom odsječku već upisano ostaje kakvo
// jest: računalo koje zna za ispad upisalo je drukčiji ispravak, pa bi ga
// ovo vraćalo.
func (p planIspravka) uskladjuje(t time.Time) bool {
	od := p.uskladiOd()
	return !od.IsZero() && t.After(od) && !p.odsjecakU(t).nesigurno
}

// istoKao ostavlja upisana očitanja za koja i drugi plan daje isti ispravak.
// drugi je plan bez kvarova koje je prepoznao program: drugo računalo ih
// možda ne vidi, a oznaka operatera stigne svima. Da se usklađuju i ostala,
// dva bi računala bez kraja vraćala jedno drugome isti zapis.
func (p planIspravka) istoKao(drugi planIspravka, upisana []models.UpisanoOcitanje) []models.UpisanoOcitanje {
	return slices.DeleteFunc(slices.Clone(upisana), func(o models.UpisanoOcitanje) bool {
		return !drugi.uskladjuje(o.Kad) || p.pomakU(o.Kad) != drugi.pomakU(o.Kad)
	})
}

// zaUpisana su već upisana preuzeta očitanja kojima se vrijednost mijenja:
// ona koja se usklađuju (uskladjuje), a ne nose ispravak iz plana, pa i kad
// je ručno koje im ga je dalo obrisano ili više ne vrijedi. Starija ostaju
// kakva jesu, jer se po njima zna koji je ispravak vrijedio, a ostaju i ona
// iz kvara, jer se ionako ne uzimaju.
func (p planIspravka) zaUpisana(upisana []models.UpisanoOcitanje, podrijetlo string, u models.Umjerenje) []models.IspravljenoOcitanje {
	_, preuzeta := razvrstajUpisana(upisana, podrijetlo)
	var out []models.IspravljenoOcitanje
	for _, o := range preuzeta {
		if o.UKvaru || !p.uskladjuje(o.Kad) {
			continue
		}
		if i, promijenjeno := uskladjeno(o, p.pomakU(o.Kad), u); promijenjeno {
			out = append(out, i)
		}
	}
	return out
}

// uskladjeno je upisano očitanje s ispravkom pomak i razlikuje li se od
// upisanog. Očitanje bez vrijednosti uređaja nema ispravka, pa ga bez
// novog ne dira ni kasnije upisano umjerenje. Kad letva ima umjerenje ili
// ispravak po ručnom, vrijednost uređaja ostaje u SirovoCm i kad se umjerenje
// i ispravak točno ponište.
func uskladjeno(o models.UpisanoOcitanje, pomak int, u models.Umjerenje) (models.IspravljenoOcitanje, bool) {
	sirovo := o.Sirovo()
	novo := u.Umjeri(sirovo) + pomak
	if novo == o.Cm || o.SirovoCm == nil && pomak == 0 {
		return models.IspravljenoOcitanje{}, false
	}
	i := models.IspravljenoOcitanje{ID: o.ID, LevelCm: novo, PomakCm: pomak}
	if u.Ima() || pomak != 0 {
		i.SirovoCm = &sirovo
	}
	return i, true
}
