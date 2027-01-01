package peers

// Upozorenja ploče na računalu s ključem mreže kad se opoziv i ponovno
// primanje istog računala ne slažu:
//
//   - uz opoziv vrijedi i potvrda izdana ključem mreže, a administrator je
//     ovdje nije potvrdio (vrijediNakonOpoziva);
//   - administrator je ovdje računalo ponovno primio ili mu dao ovlast, a
//     drugo računalo s ključem mreže, dok za to nije znalo, opozvalo je svoju
//     obnovu izdanu poslije toga, pa je opoziv pokrio i primanje
//     (pokrivenoPrimanje). Takav opoziv nosi trenutak obnove i ne da se
//     razlikovati od drugih prije nego što stigne, pa program pristup ne vraća
//     sam, nego kaže da računalo treba primiti ponovno.

import (
	"context"
	"crypto/ed25519"
	"log"
	"slices"
	"time"

	"gocop/internal/razmjena"
)

// trajanjeObavijesti je koliko najdulje stoji upozorenje koje ne traži da se
// išta napravi
const trajanjeObavijesti = 30 * 24 * time.Hour

// upozorenjaVrste su upozorenja za vrstu potvrde
type upozorenjaVrste struct {
	vrsta                string
	vrijedi, pokrivenaJe VrstaUpozorenja
}

// redUpozorenja: ovlast se javlja samo kad članstvo nije razlog
var redUpozorenja = []upozorenjaVrste{
	{OpozivClanstva, UpozorenjeClanNakonOpoziva, UpozorenjePrimanjeOpozvano},
	{OpozivOvlasti, UpozorenjeOvlastNakonOpoziva, UpozorenjeDanaOvlastOpozvana},
}

// upozorenjaNakonOpoziva su ta upozorenja, na računalu s ključem mreže. Na
// sebe ovo računalo ne upozorava: samo sebe ne može ni opozvati ni potvrditi,
// to se radi na drugom računalu s ključem mreže, koje ima isto upozorenje.
func (s *Service) upozorenjaNakonOpoziva(ctx context.Context) []Upozorenje {
	mreza := s.kljucMrezeOvdje()
	if mreza == nil {
		return nil
	}
	svjesna, err := s.svjesnaPrimanja(ctx)
	if err != nil {
		log.Printf("razmjena: ponovna primanja se ne daju pročitati: %v", err)
	}
	stanja, err := s.ucitajStanja(ctx, mreza.Public, nil)
	if err != nil {
		return nil // javlja upozorenjeClanstavaNecitljivih
	}
	imena := map[VrstaUpozorenja][]string{}
	for _, k := range slices.DeleteFunc(stanja.kljucevi(), func(k string) bool { return k == s.node.PublicKey() }) {
		vrsta, id := stanja.upozorenjeKljuca(mreza.Public, svjesna, k)
		imena[vrsta] = append(imena[vrsta], id)
	}
	var out []Upozorenje
	for _, v := range redUpozorenja {
		out = append(out, s.upozorenjeImena(ctx, v.vrijedi, imena[v.vrijedi])...)
		out = append(out, s.upozorenjeImena(ctx, v.pokrivenaJe, imena[v.pokrivenaJe])...)
	}
	return out
}

// upozorenjeKljuca je prvo upozorenje za taj ključ i ime njegova računala.
// Bez upozorenja oboje je prazno.
func (sp stanjaPotvrda) upozorenjeKljuca(mreza ed25519.PublicKey, svjesna map[vrstaIKljuc]time.Time, kljuc string) (VrstaUpozorenja, string) {
	for _, v := range redUpozorenja {
		st, svjesno := sp.za(v.vrsta, kljuc), svjesna[vrstaIKljuc{v.vrsta, kljuc}]
		if id := st.vrijediNakonOpoziva(mreza, svjesno); id != "" {
			return v.vrijedi, id
		}
		if id := st.pokrivenoPrimanje(mreza, svjesno); id != "" {
			return v.pokrivenaJe, id
		}
	}
	return "", ""
}

// pokrivenoPrimanje je ime računala koje je administrator ovdje svjesno primio
// (svjesno), a ne vrijedi mu više ništa samo zato što je drugo računalo
// opozvalo svoju obnovu (opozivObnove); inače prazno. Čim netko to
// računalo ponovno primi ili ga svjesno opozove, više se ne javlja.
func (st *stanjePotvrda) pokrivenoPrimanje(mreza ed25519.PublicKey, svjesno time.Time) (cvor string) {
	sada := time.Now()
	bez := stanjePotvrda{potvrde: st.potvrde, opozivi: slices.DeleteFunc(slices.Clone(st.opozivi), func(op Opoziv) bool {
		return opozivObnove(mreza, op, sada)
	})}
	if svjesno.IsZero() || bez.zadnjiOpoziv(mreza).After(svjesno) {
		return ""
	}
	for _, p := range st.potvrde {
		if !p.traje(sada) || p.opozvana(bez.opozivi) {
			continue
		}
		if !p.opozvana(st.opozivi) {
			return ""
		}
		cvor = p.cvor
	}
	return cvor
}

// opozivObnove: opoziv je, u zadnjih trajanjeObavijesti, program na računalu s
// ključem mreže sam napisao za svoju obnovu (zapisiOpoziveObnove). Takav nosi
// trenutak obnove, raniji od onog kad je potpisan, a opoziv koji zada
// administrator nosi „sada”. Sekunda razlike je za slučaj da se ona promijeni
// dok se piše.
func opozivObnove(mreza ed25519.PublicKey, op Opoziv, sada time.Time) bool {
	return op.Potpisnik == razmjena.PublicKeyString(mreza) &&
		op.OpozvanoAt.Sub(op.IssuedAt) > time.Second && sada.Sub(op.OpozvanoAt) < trajanjeObavijesti
}
