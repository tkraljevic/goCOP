package arhiva

// GreskaStabla je greška gradnje koja dolazi iz datoteke same letve u
// stablu: niz bez ijednog čitljivog retka (i kad ih popis kvarova sve
// odvoji), vrijeme ili vrijednost u retku koji se ne čitaju. Takva greška ne
// prolazi sama od sebe: ista gradnja stane na istom mjestu dok netko ne
// ispravi datoteku. Posao koji gradi svaki sat zato je ne ponavlja do idućeg
// ulaganja (Dunaföldvár, prosinac 2026.). Zauzeta arhiva, greške diska i
// popis kvarova koji se ne da pročitati nisu greške stabla: popis je
// zajednički svim letvama, pa bi jedan loš redak zaustavio sve letve do
// sutra.
type GreskaStabla struct{ Err error }

func (g *GreskaStabla) Error() string { return g.Err.Error() }

func (g *GreskaStabla) Unwrap() error { return g.Err }

// greskaStabla omota grešku čitanja stabla; nil ostaje nil.
func greskaStabla(err error) error {
	if err == nil {
		return nil
	}
	return &GreskaStabla{Err: err}
}
