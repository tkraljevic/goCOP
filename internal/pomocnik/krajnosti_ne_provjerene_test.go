package pomocnik

import "testing"

// neProvjereneKrajnosti je rečenica koju stranica letve daje kad se ne zna
// jesu li očitanja kvar mjernog uređaja (web.KrajnostiNeProvjerene).
const neProvjereneKrajnosti = "Najviši i najniži vodostaj sad se ne daju provjeriti."

// Kad se krajnosti ne daju provjeriti, get_station kaže upravo to, a ne
// opću rečenicu da krajnosti nisu poznate.
func TestGetStationKrajnostiNeProvjerene(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	kr := &lazneKrajnosti{krajnosti: map[string]KrajnostiLetve{"p-brdo": {Izostavljeno: neProvjereneKrajnosti}}}
	s := o.servisSKrajnostima(t, kr)
	l := pozovi[LetvaJa](t, s, izmisljeni("aanic", vodocuvar()), "get_station", `{"station":"p-brdo"}`)
	if l.Highest != nil || l.Lowest != nil || l.ExtremesNote != neProvjereneKrajnosti {
		t.Errorf("krajnosti %+v %+v, napomena %q", l.Highest, l.Lowest, l.ExtremesNote)
	}
}

// get_history uz krajnosti iz niza daje istu rečenicu kao kartica letve.
func TestGetHistoryKrajnostiNeProvjerene(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	pov := izmisljenaPovijest()
	pov.Krajnosti, pov.KrajnostiNapomena = nil, neProvjereneKrajnosti
	s := o.servisPovijesti(t, &laznaPovijest{pov: pov})
	out := pozovi[OdgovorPovijesti](t, s, izmisljeni("aanic", vodocuvar()), "get_history", `{"station":"Ravnica"}`)
	if len(out.FromSeries) != 0 || out.ExtremesNote != neProvjereneKrajnosti {
		t.Errorf("krajnosti iz niza %+v, napomena %q", out.FromSeries, out.ExtremesNote)
	}
}
