package prognoza

// Prognoza unatrag. Nagybajcs je vrh lanca Dunava: računa se samo iz
// Wildungsmauera, 10 sati uzvodno, a Wildungsmauer prognozu nema. Dalje od
// 10. sata lanac zato nosi njegovo zadnje mjerenje, pa Nagybajcs stoji ravno i
// kad Mađari najavljuju val (izdanje 9. 12. 2026.: Komárom raste, Nagybajcs
// stoji). Kišu gornjeg Dunava i Morave nosi samo dnevni model Komároma
// (UgadjanjeCvorova), 33 km i oko 5 sati nizvodno.
//
// Odluke (9. 12. 2026.): dalje od dosega lanca Nagybajcs se računa unatrag iz
// naše prognoze Komároma, istim odnosom na dnevnim vrijednostima kao prenesene
// srpske letve. Računa se poslije lanca i ne vraća se u nj, jer Komárom uči iz
// Nagybajcsa. Satna prognoza završava 5 sati prije Komároma, jer dalje nema
// izvora. Svježina i pomak čitaju samo ono što je Komárom sam izmjerio, bez
// druge obale i susjeda. Bez svježeg Komároma iz glavnog računa s dnevnim
// modelom prognoza ide samo do dosega lanca, uz napomenu.
//
// Mjereno 9. 12. 2026. (goCOP-private, nagybajcs-iz-komaroma): na arhivi
// 2024.–2026. odnos drži ±15 cm, a sadašnji lanac za 96 h promašuje 64 cm,
// kad voda raste 105; na 45 izdanja od 22. 10. unatrag 24/28/34 cm za
// 48/72/96 h prema 27/34/39 lanca, blizu mađarske prognoze.

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// LetvaUnatrag je letva kojoj se prognoza dalje od dosega lanca računa unatrag iz
// nizvodne letve.
type LetvaUnatrag struct {
	Letva, Izvor string
	Kasni        int64 // sati koliko voda putuje od letve do izvora
	Lanac        int64 // dokle lanac letve ima pravi ulaz, sati od izdanja
}

// UnatragLetve su letve s prognozom unatrag.
var UnatragLetve = []LetvaUnatrag{
	{Letva: "nagybajcs", Izvor: "komarom", Kasni: 5, Lanac: 10},
}

// KljucUnatrag je prefiks izbora prognoze unatrag. Inačica 1 je račun
// unatrag (opis „izvor|rasap|dana|pomak|lanac|kasni”), −1 prognoza samo do dosega
// lanca (opis je razlog, za napomenu).
const KljucUnatrag = "unatrag:"

// unatrag dopunjuje izdanje prognozom unatrag za letve iz UnatragLetve.
// Zove se kad su lanac i dnevni model gotovi.
func (o *Osvjezivac) unatrag(ctx context.Context, ishod *Ishod, od time.Time) {
	odnosi := o.prijenosiZaDanas(ctx)
	for _, u := range UnatragLetve {
		if !slices.ContainsFunc(ishod.Izdane, func(i Izdana) bool { return i.Letva == u.Letva }) {
			continue
		}
		o.unatragLetve(ctx, ishod, od, u, odnosi)
	}
}

// unatragLetve skida lanac letve dalje od dosega i, kad izvor to dopušta,
// stavlja račun unatrag: satno iz satne prognoze izvora pomaknute za vrijeme
// putovanja, dnevno iz dnevne.
func (o *Osvjezivac) unatragLetve(ctx context.Context, ishod *Ishod, od time.Time, u LetvaUnatrag, odnosi map[string]Prijenos) {
	sada := ishod.Sada
	ishod.Izdane = slices.DeleteFunc(ishod.Izdane, func(i Izdana) bool { return i.Letva == u.Letva && i.Ciljni > sada+u.Lanac })
	p, ima := odnosi[u.Letva]
	razlog := o.razlogBezUnatrag(ctx, ishod, u, ima, od)
	var satne []Izdana
	pomak := 0.0
	if razlog == "" {
		pomak = o.pomakUnatrag(ctx, u, p, sada, od)
		if satne = satneUnatrag(ishod, u, p, pomak); len(satne) == 0 {
			razlog = u.Izvor + " nema satne prognoze"
		}
	}
	if razlog != "" {
		ishod.Izbor[KljucUnatrag+u.Letva] = Izbor{Inacica: -1, Opis: fmt.Sprintf("dalje od %d h nema prognoze: %s", u.Lanac, razlog)}
		return
	}
	ishod.Izdane = append(ishod.Izdane, satne...)
	ishod.Izdane = append(ishod.Izdane, o.uDrugojVelicini(ctx, satne)...)
	ishod.Dnevne = append(ishod.Dnevne, dnevneUnatrag(ishod.Dnevne, u, p, pomak)...)
	ishod.Izbor[KljucUnatrag+u.Letva] = Izbor{Inacica: 1, Opis: fmt.Sprintf("%s|%.1f|%d|%.0f|%d|%d", u.Izvor, p.Rasap, p.Dana, pomak, u.Lanac, u.Kasni)}
}

// razlogBezUnatrag kaže zašto se unatrag ne računa; prazno kad se računa.
// Izvor mora imati odnos, svježe mjerenje i glavni račun s dnevnim modelom.
func (o *Osvjezivac) razlogBezUnatrag(ctx context.Context, ishod *Ishod, u LetvaUnatrag, imaOdnos bool, od time.Time) string {
	_, cvor := ishod.Izbor["cvor:"+u.Izvor]
	switch {
	case !imaOdnos:
		return "odnos za račun unatrag nije naučen"
	case !o.svjezMjereno(ctx, u.Izvor, ishod.Sada, od):
		return u.Izvor + " nema svježih mjerenja"
	case ishod.Izbor[u.Izvor].Inacica != 0:
		return u.Izvor + " se računa iz rezerve"
	case !cvor:
		return u.Izvor + " ovaj put nema dnevni model s kišom"
	}
	return ""
}

// dnevneUnatrag su dnevne vrijednosti letve iz dnevne prognoze izvora.
func dnevneUnatrag(dnevne []DnevnaIzdana, u LetvaUnatrag, p Prijenos, pomak float64) []DnevnaIzdana {
	var out []DnevnaIzdana
	for _, d := range dnevne {
		if d.Letva != u.Izvor {
			continue
		}
		c, w := p.U([]float64{d.Vrijednost})+pomak, p.sirina([]float64{d.Raspon()})
		out = append(out, DnevnaIzdana{Letva: u.Letva, Izdano: d.Izdano, Dan: d.Dan, Ciljni: d.Ciljni,
			Vrijednost: c, Dolje: c - w, Gore: c + w, Model: d.Model})
	}
	return out
}

// satneUnatrag su satne vrijednosti letve od kraja njezina lanca do kraja
// satne prognoze izvora umanjenog za vrijeme putovanja: letva u satu t je
// izvor u t + Kasni. Dalje od toga izvor nema prognozu, pa je nema ni letva.
func satneUnatrag(ishod *Ishod, u LetvaUnatrag, p Prijenos, pomak float64) []Izdana {
	izvor, kraj, krajLanca := izvorUnatrag(ishod, u)
	var out []Izdana
	for t := krajLanca + 1; t+u.Kasni <= kraj; t++ {
		x, ima := izvor[t+u.Kasni]
		if !ima {
			continue
		}
		c, w := p.U([]float64{x.Vrijednost})+pomak, p.sirina([]float64{x.Raspon()})
		out = append(out, Izdana{Letva: u.Letva, Velicina: "vodostaj", Izdano: ishod.Sada, Ciljni: t,
			Vrijednost: c, Dolje: c - w, Gore: c + w, Model: x.Model})
	}
	return out
}

// izvorUnatrag je satna prognoza vodostaja izvora unaprijed s njezinim zadnjim
// satom, i zadnji sat lanca letve (barem sat izdanja).
func izvorUnatrag(ishod *Ishod, u LetvaUnatrag) (izvor map[int64]Izdana, kraj, krajLanca int64) {
	izvor, krajLanca = map[int64]Izdana{}, ishod.Sada
	for _, i := range ishod.Izdane {
		switch {
		case i.Velicina != "vodostaj":
		case i.Letva == u.Izvor && i.Ciljni > ishod.Sada:
			izvor[i.Ciljni], kraj = i, max(kraj, i.Ciljni)
		case i.Letva == u.Letva:
			krajLanca = max(krajLanca, i.Ciljni)
		}
	}
	return izvor, kraj, krajLanca
}

// svjezMjereno javlja ima li letva vlastito mjerenje najviše ZaostatakVrha
// sati staro. Rupa ili kvar letve ne popunjava se drugom obalom ni susjedima,
// jer bi tada izgledala svježe.
func (o *Osvjezivac) svjezMjereno(ctx context.Context, letva string, sada int64, od time.Time) bool {
	_, ima := o.mjerenoDo(ctx, letva, sada, od, false)
	return ima
}

// mjerenoDo je zadnje mjerenje letve do sata sada, ako nije starije od
// ZaostatakVrha sati. Uz zamjena se rupe popunjavaju drugom obalom i
// susjedima (ucitajNiz), inače se čita samo izmjereno (ucitajIzmjereni).
func (o *Osvjezivac) mjerenoDo(ctx context.Context, letva string, sada int64, od time.Time, zamjena bool) (float64, bool) {
	n, err := o.ucitajNizZ(ctx, Izvor{Letva: letva, Velicina: "vodostaj"}, od, zamjena)
	if err != nil {
		return 0, false
	}
	z, ima := n.ZadnjiSatDo(sada)
	if !ima || sada-z > ZaostatakVrha {
		return 0, false
	}
	return n.U(z)
}

// pomakUnatrag je odstupanje mjerenja letve od odnosa u satu izdanja, kao kod
// prenesenih letvi: drži se kroz cijelu prognozu, ako nije veće od
// PomakPrijenosaNajvise rasapa.
func (o *Osvjezivac) pomakUnatrag(ctx context.Context, u LetvaUnatrag, p Prijenos, sada int64, od time.Time) float64 {
	vl, ok1 := o.mjerenoDo(ctx, u.Letva, sada, od, false)
	vi, ok2 := o.mjerenoDo(ctx, u.Izvor, sada, od, false)
	if !ok1 || !ok2 {
		return 0
	}
	if d := vl - p.U([]float64{vi}); d <= PomakPrijenosaNajvise*p.Rasap && d >= -PomakPrijenosaNajvise*p.Rasap {
		return d
	}
	return 0
}
