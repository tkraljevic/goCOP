package javnivodostaji

// Ispravak po ručnom očitanju i kvar mjernog uređaja (Odluke (19. 12. 2026.)
// i (23. 12. 2026.)).
//
// Dok je uređaj u kvaru, razlika između ručnog očitanja i uređaja govori o
// kvaru, a ne o odstupanju. Zato se ručno očitanje u vrijeme kvara, i ono uz
// koje je najbliža vrijednost uređaja iz kvara, za ispravak ne gleda: ne daje
// ga, ne potvrđuje i ne ukida. Ručno prije kvara i ono poslije njega smiju
// jedno drugo potvrditi.
//
// Kvar je razdoblje koje je označio operater i ono koje je program prepoznao,
// a potvrdila susjedna letva. Sati kvara i dalje se broje kao javljanje
// uređaja: kvar nije ispad, pa prvo ručno poslije njega ne postaje odmah
// ispravak.
//
// Do novog ručnog očitanja vrijedi ispravak od prije kvara. Zato se, kad kvar
// zahvaća početak raspona ili zadnje ručno prije njega, upisana očitanja
// čitaju od početka kvara. Ona iz kvara se ne usklađuju s planom, pa se po
// njima ne zna uvijek ispravak koji je vrijedio (ispravak_pocetak.go).

import (
	"context"
	"errors"
	"slices"
	"time"

	"gocop/internal/models"
)

// ulazIspravka je što račun ispravka uzima iz baze. Kad je program prepoznao
// kvar, plan se slaže dvaput: uz sve kvarove i samo uz one koje je označio
// operater, kao na računalu koje prepoznati ne vidi (istoKao).
type ulazIspravka struct {
	ulazPlana
	bezPrepoznatih *ulazPlana // nil kad program nije prepoznao kvar
	odbaceni       map[int64]bool
	preuzimanja    []models.Preuzimanje
}

// ulazPlana su očitanja za plan ispravka uz jedan skup kvarova uređaja.
type ulazPlana struct {
	upisana []models.UpisanoOcitanje
	pocetak time.Time // od kada ručna očitanja mijenjaju plan
	kvar    models.RazdobljaKvara
}

// zaRacunIspravka čita upisana očitanja letve od trenutka pocetak do
// trenutka do, a kad treba i starija (dopuniRanijim), odbačene sate, uspješna
// preuzimanja i kvarove uređaja.
func (u *Uvoznik) zaRacunIspravka(ctx context.Context, st *models.Station, podrijetlo string, pocetak, do time.Time) (ulazIspravka, error) {
	z := ulazIspravka{ulazPlana: ulazPlana{pocetak: pocetak}}
	var err error
	id := st.ID.String()
	u.neprovjereni.Delete(id)
	if z.upisana, err = u.Spremiste.Vodostaji(ctx, id, pocetak, do); err != nil {
		return z, err
	}
	od := pocetak
	if imaIspravka(z.upisana) {
		if od, err = u.uzKvarove(ctx, st, podrijetlo, do, &z); err != nil {
			return z, err
		}
	}
	if z.odbaceni, err = u.Spremiste.OdbaceniSati(ctx, id, pocetak, do); err != nil {
		return z, err
	}
	z.preuzimanja, err = u.Spremiste.Preuzimanja(ctx, id, od.Add(-rasponIspravka))
	return z, err
}

// imaIspravka javlja ima li među upisanima ručno ili ispravljeno očitanje.
// Bez njih ispravka nema, pa se kvarovi ne moraju ni tražiti.
func imaIspravka(upisana []models.UpisanoOcitanje) bool {
	return slices.ContainsFunc(upisana, func(o models.UpisanoOcitanje) bool { return vrijediRucno(o) || o.SirovoCm != nil })
}

// uzKvarove dodaje ulazu kvarove uređaja i starija očitanja koja zbog njih
// treba pročitati. Vraća od kada je čitano. Kad se ne zna je li uređaj bio u
// kvaru, ručna očitanja se ne gledaju: do idućeg preuzimanja vrijedi
// ispravak zadnjeg preuzetog, a stranica letve to kaže (KvarNeprovjeren).
func (u *Uvoznik) uzKvarove(ctx context.Context, st *models.Station, podrijetlo string, do time.Time, z *ulazIspravka) (time.Time, error) {
	od := z.pocetak
	oznaceni, err := u.Spremiste.OznakeKvara(ctx, st.ID.String())
	if err != nil {
		return od, err
	}
	prepoznati, err := u.prepoznatiKvarovi(ctx, st.Code, od.Add(-rasponIspravka), do)
	if err != nil {
		u.neprovjereni.Store(st.ID.String(), true)
		u.Zapisnik("javni vodostaji: %s: ne može se provjeriti je li uređaj bio u kvaru, pa novi ispravak po ručnom očitanju nije uveden i ostaje kakav je bio: %v", st.Name, err)
		_, z.upisana = razvrstajUpisana(z.upisana, podrijetlo)
		return od, nil
	}
	z.kvar = oznaceni
	if len(prepoznati) > 0 {
		samoOznaceni := z.ulazPlana
		z.bezPrepoznatih, z.kvar = &samoOznaceni, slices.Concat(oznaceni, prepoznati)
		if od, err = u.dopuniRanijim(ctx, st, podrijetlo, do, &samoOznaceni); err != nil {
			return od, err
		}
	}
	citano, err := u.dopuniRanijim(ctx, st, podrijetlo, do, &z.ulazPlana)
	return ranije(od, citano), err
}

// KvarNeprovjeren javlja da zadnje preuzimanje letve nije moglo provjeriti
// je li uređaj bio u kvaru, pa novi ispravak po ručnom očitanju nije uveden.
// Zna to samo računalo koje letvu preuzima.
func (u *Uvoznik) KvarNeprovjeren(stationID string) bool {
	_, ima := u.neprovjereni.Load(stationID)
	return ima
}

// dopuniRanijim čita starija upisana očitanja dok god učitano počinje usred
// kvara ili se po njemu ne zna ispravak prije poništenog ručnog
// (prijePonistenog). Vraća od kada je čitano.
func (u *Uvoznik) dopuniRanijim(ctx context.Context, st *models.Station, podrijetlo string, do time.Time, z *ulazPlana) (time.Time, error) {
	od := z.pocetak
	for {
		citaj, pocetak := z.prijePonistenog(podrijetlo, od, st.Umjeri)
		citaj = ranije(citaj, ranijiPocetak(z.kvar, z.upisana, podrijetlo, od, st.Umjeri))
		if citaj.Equal(od) && pocetak.Equal(z.pocetak) {
			return od, nil
		}
		od, z.pocetak = citaj, pocetak
		var err error
		if z.upisana, err = u.Spremiste.Vodostaji(ctx, st.ID.String(), od, do); err != nil {
			return od, err
		}
	}
}

// rokPrepoznavanja je koliko preuzimanje jedne letve čeka prepoznate
// kvarove. Nakon pokretanja programa svojstva letve tek treba naučiti iz
// arhive, a druge letve u krugu i upis već preuzetih očitanja ne smiju to
// čekati.
const rokPrepoznavanja = 20 * time.Second

// errPrepoznavanjePredugo: prepoznavanje kvara nije stiglo u roku
var errPrepoznavanjePredugo = errors.New("svojstva letve još se uče iz arhive")

// prepoznatiKvarovi su potvrđeni kvarovi letve (Uvoznik.Kvarovi), čekani
// najviše rokPrepoznavanja; bez prepoznavanja nijedan. Započeto učenje ide
// dalje i poslije roka, pa ga idući krug zatekne gotovo.
func (u *Uvoznik) prepoznatiKvarovi(ctx context.Context, sifra string, od, do time.Time) (models.RazdobljaKvara, error) {
	if u.Kvarovi == nil {
		return nil, nil
	}
	var kvarovi models.RazdobljaKvara
	gotovo := make(chan error, 1)
	go func() {
		k, err := u.Kvarovi(ctx, sifra, od, do)
		kvarovi = k
		gotovo <- err
	}()
	rok := time.NewTimer(rokPrepoznavanja)
	defer rok.Stop()
	select {
	case err := <-gotovo:
		return kvarovi, err
	case <-rok.C:
		return nil, errPrepoznavanjePredugo
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// ranijiPocetak je od kada treba čitati upisana očitanja da ispred kvara
// bude vidljiv ispravak koji je tada vrijedio i zadnje ručno očitanje:
// početak kvara koji zahvaća trenutak od ili neko od očitanja prije njega.
// Trenutak od kad takvog kvara nema.
func ranijiPocetak(kvar models.RazdobljaKvara, upisana []models.UpisanoOcitanje, podrijetlo string, od time.Time, umjeri func(int) int) time.Time {
	raniji := od
	if p, uKvaru := kvar.Pocetak(od); uKvaru {
		raniji = p
	}
	_, preuzeta := razvrstajUpisana(upisana, podrijetlo)
	for _, o := range upisana {
		if !o.Kad.Before(od) {
			continue
		}
		if p, uKvaru := kvarUz(o, kvar, nil, preuzeta, umjeri); uKvaru {
			raniji = ranije(raniji, ranije(p, o.Kad))
		}
	}
	return raniji
}

// kvarUz je početak kvara zbog kojeg upisano očitanje ne smije u račun
// ispravka: onog u kojem je očitano, a za ručno i onog iz kojeg je
// vrijednost uređaja s kojom se uspoređuje. Netočno kad takvog nema.
func kvarUz(o models.UpisanoOcitanje, kvar models.RazdobljaKvara, redci []Redak, preuzeta []models.UpisanoOcitanje, umjeri func(int) int) (time.Time, bool) {
	p, uKvaru := kvar.Pocetak(o.Kad)
	if uKvaru || !o.Rucno {
		return p, uKvaru
	}
	_, kad, ima := sirovoUKad(o.Kad, redci, preuzeta, umjeri)
	if !ima {
		return p, false
	}
	return kvar.Pocetak(kad)
}

// izvanKvara označava očitanja iz vremena kvara (kvarUz). Ručno takvo za
// račun ispravka ne vrijedi (Ponisteno), a preuzeto ostaje, da se vidi kad
// je uređaj javljao.
func izvanKvara(kvar models.RazdobljaKvara, upisana []models.UpisanoOcitanje, redci []Redak, podrijetlo string, umjeri func(int) int) []models.UpisanoOcitanje {
	if len(kvar) == 0 {
		return upisana
	}
	_, preuzeta := razvrstajUpisana(upisana, podrijetlo)
	out := slices.Clone(upisana)
	for i, o := range out {
		_, uKvaru := kvarUz(o, kvar, redci, preuzeta, umjeri)
		out[i].UKvaru, out[i].Ponisteno = uKvaru, o.Ponisteno || o.Rucno && uKvaru
	}
	return out
}

// vrijediRucno javlja da je očitanje ručno i da za ispravak vrijedi.
func vrijediRucno(o models.UpisanoOcitanje) bool { return o.Rucno && !o.Ponisteno }

// prijeKvara su preuzeta očitanja prije prvog kvara među njima: ispravak
// zadnjeg od njih vrijedi i poslije kvara. Očitanja iz kvara i poslije njega
// mogu nositi ispravak upisan dok se za kvar još nije znalo. Kad između
// zadnjeg ručnog prije raspona (ranija) i kvara nema nijednog preuzetog,
// ispravak koji je to ručno postavilo nose tek očitanja iz kvara, pa ostaju
// sva; isto kad prije kvara nema ničega.
func prijeKvara(preuzeta, ranija []models.UpisanoOcitanje) []models.UpisanoOcitanje {
	k := slices.IndexFunc(preuzeta, func(o models.UpisanoOcitanje) bool { return o.UKvaru })
	if k < 1 || len(ranija) > 0 && !preuzeta[k-1].Kad.After(ranija[len(ranija)-1].Kad) {
		return preuzeta
	}
	return preuzeta[:k]
}

// ranije je raniji od dva trenutka.
func ranije(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
