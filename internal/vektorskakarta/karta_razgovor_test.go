package vektorskakarta

// Dijelovi karte kao dodatni korak razgovora, bez razmjene: veza je
// podmetnuta (peers.VezaKoraka je sučelje). Testovi karte s pravim
// razgovorom dvaju čvorova su u peers_test (internal/peers, karta_*_test.go),
// jer razgovor bez mreže i okvir tijeka ima samo paket peers.

import (
	"testing"

	"gocop/internal/peers"
	"gocop/internal/razmjena"
)

// vezaKorakaULAN je veza lokalnom mrežom, za korak bez pravog razgovora
type vezaKorakaULAN struct{}

func (vezaKorakaULAN) Put() razmjena.Put      { return razmjena.PutLAN }
func (vezaKorakaULAN) Pozivatelj() bool       { return true }
func (vezaKorakaULAN) LokalnaMreza() bool     { return true }
func (vezaKorakaULAN) IstaLokalnaMreza() bool { return true }

// uOstatku su stavke koje razmjena od Daj pošalje: redom dok stanu u o, po
// len(Podaci) i po broju stavki, a prva koja ne stane prekida popis
// (peers.Ostatak; u razmjeni stavkeUOstatku). Ovo je kopija pravila
// razmjene; uz pravo pravilo isto provjerava
// TestDajKarteURazgovoruStajeUOstatak (peers_test).
func uOstatku(stavke []peers.StavkaKoraka, o peers.Ostatak) []peers.StavkaKoraka {
	bajtova := o.Bajtova
	for i, st := range stavke {
		if i >= o.Stavki || int64(len(st.Podaci)) > bajtova {
			return stavke[:i]
		}
		bajtova -= int64(len(st.Podaci))
	}
	return stavke
}

// Karta broji poslano prije nego što biblioteka reže (stavkeUOstatku), a
// broj je ipak točan: Daj daje samo ono što stane u ostatak, pa biblioteka
// ništa ne odreže, ni uz ostatak manji od nule
func TestDajKarteStajeUOstatak(t *testing.T) {
	k, _, izvor := kartaUDijelovima(t, 1000, 128, 9)
	d, _ := prijenosU(izvor, &k)
	smiri(d)
	for _, c := range []struct {
		o    peers.Ostatak
		ide  int
		opis string
	}{
		{peers.Ostatak{Bajtova: 1 << 20, Stavki: 200}, 8, "sve stane"},
		{peers.Ostatak{Bajtova: 300, Stavki: 200}, 2, "ograda bajtova"},
		{peers.Ostatak{Bajtova: 1 << 20, Stavki: 3}, 3, "ograda stavki"},
		{peers.Ostatak{Bajtova: 0, Stavki: 5}, 0, "bez bajtova"},
		{peers.Ostatak{Bajtova: -1, Stavki: 5}, 0, "bajtova manje od nule"},
		{peers.Ostatak{Bajtova: 1 << 20, Stavki: 0}, 0, "bez stavki"},
		{peers.Ostatak{Bajtova: 1 << 20, Stavki: -1}, 0, "stavki manje od nule"},
	} {
		tk := &tijekKarte{d: d, v: vezaKorakaULAN{}, ograde: zadaneOgrade}
		dao := tk.Daj(k.Dijelovi, c.o)
		if ide := uOstatku(dao, c.o); len(dao) != c.ide || len(ide) != len(dao) || tk.poslano != len(ide) {
			t.Errorf("%s: dao %d, ide %d, poslano %d, a treba %d", c.opis, len(dao), len(ide), tk.poslano, c.ide)
		}
	}
}
