package models

import (
	"fmt"
	"time"
)

// Čekanje ručnog očitanja (Odluke (19. 12. 2026.)): dok ručno očitanje ne
// potvrdi vrijednosti mjernog uređaja, one ne ulaze ni u prognozu ni u
// arhivu, a stranica letve, popis Očitanja i alati pokazuju zašto. Čekanje
// traje do idućeg ručnog očitanja, koliko god ga dugo nema, i dok poslije
// njega ne stigne prvo preuzeto očitanje uređaja: tek tada je ispravak po
// tom ručnom upisan i unatrag.

// DrziPreuzimanjaDana je koliko dana računalo pamti svoja uspješna
// preuzimanja letve, po kojima zna je li rupa bila ispad uređaja: koliko i
// javna očitanja, da dokaz ispada ne nestane prije idućeg ručnog očitanja.
const DrziPreuzimanjaDana = 90

// StanjeCekanja kaže zašto vrijednosti mjernog uređaja čekaju ručno
// očitanje. Ime je i razlog retka u popisu kvarova programa.
type StanjeCekanja string

const (
	// CekaNakonIspada: uređaj se javio poslije dokazanog ispada, a ispravak
	// od prije ispada čeka potvrdu (StanjeIspravka.CekaRucnoNakonIspada).
	CekaNakonIspada StanjeCekanja = "nakon-ispada"
	// CekaDrugoRucno: zadnje ručno očitanje dalo je novu razliku prema
	// uređaju, koja čeka potvrdu drugim ručnim (StanjeIspravka.CekaPotvrdu).
	CekaDrugoRucno StanjeCekanja = "ceka-drugo-rucno"
	// CekaRazlikaVecaOd150: ručno očitanje i uređaj razlikuju se više od
	// NajveciIspravak (StanjeIspravka.PrevelikaRazlika).
	CekaRazlikaVecaOd150 StanjeCekanja = "razlika-veca-od-150"
)

// JeCekanje javlja je li razlog retka popisa kvarova programa čekanje
// ručnog očitanja.
func JeCekanje(razlog string) bool {
	switch StanjeCekanja(razlog) {
	case CekaNakonIspada, CekaDrugoRucno, CekaRazlikaVecaOd150:
		return true
	}
	return false
}

// Napomena je kratka rečenica o stanju za popis kvarova programa i natpis
// izdvojenih sati.
func (s StanjeCekanja) Napomena() string {
	switch s {
	case CekaNakonIspada:
		return "mjerni uređaj poslije ispada čeka ručno očitanje"
	case CekaDrugoRucno:
		return "razlika prema mjernom uređaju čeka drugo ručno očitanje"
	}
	return fmt.Sprintf("ručno očitanje i mjerni uređaj razlikuju se više od %d cm", NajveciIspravak)
}

// CekanjeRucnog je razdoblje u kojem vrijednosti mjernog uređaja letve
// čekaju ručno očitanje: od očitanja u trenutku Od, zbog Stanje. Nula kad
// ništa ne čeka.
type CekanjeRucnog struct {
	Od     time.Time
	Stanje StanjeCekanja
}

// Ceka javlja čekaju li vrijednosti uređaja ručno očitanje.
func (c CekanjeRucnog) Ceka() bool { return !c.Od.IsZero() }

// Recenica je ono što stranica letve, popis Očitanja i alati kažu o
// čekanju: zašto i dokle prognoza ne uzima vrijednosti uređaja. Prazno kad
// ništa ne čeka.
func (c CekanjeRucnog) Recenica() string {
	dok := " Dok ne stigne ručno očitanje, prognoza ne uzima vrijednosti uređaja."
	switch {
	case !c.Ceka():
		return ""
	case c.Stanje == CekaNakonIspada:
		return "Mjerni uređaj javlja se od " + DanSat(c.Od) + " poslije ispada, a ispravak od prije ispada čeka potvrdu ručnim očitanjem." + dok
	case c.Stanje == CekaDrugoRucno:
		return "Zadnje ručno očitanje dalo je novu razliku prema mjernom uređaju, a ona čeka potvrdu drugim ručnim očitanjem." + dok
	}
	return fmt.Sprintf("Ručno očitanje i mjerni uređaj razlikuju se više od %d cm.", NajveciIspravak) +
		" Dok se opet ne slože, prognoza ne uzima vrijednosti uređaja."
}

// DanSat je trenutak po našem vremenu kao „19. 12. u 07:00”.
func DanSat(t time.Time) string {
	t = t.In(Zagreb)
	return fmt.Sprintf("%d. %d. u %s", t.Day(), int(t.Month()), t.Format("15:04"))
}

// Cekanje je čekanje ručnog očitanja po stanju ispravka. Razlika veća od
// NajveciIspravak i nova razlika čekaju od ručnog očitanja koje ih je dalo,
// a uz niz ručnih s prevelikom razlikom ispred njega od prvog u nizu
// (RazlikaOd). Poslije dokazanog ispada čeka se od kraja prve duge rupe
// (CekaOd).
func (s StanjeIspravka) Cekanje() CekanjeRucnog {
	od := s.RucnoKad
	if !s.RazlikaOd.IsZero() {
		od = s.RazlikaOd
	}
	switch {
	case s.PrevelikaRazlika():
		return CekanjeRucnog{Od: od, Stanje: CekaRazlikaVecaOd150}
	case s.CekaPotvrdu():
		return CekanjeRucnog{Od: od, Stanje: CekaDrugoRucno}
	case s.CekaRucnoNakonIspada() && !s.CekaOd.IsZero():
		return CekanjeRucnog{Od: s.CekaOd, Stanje: CekaNakonIspada}
	case s.CekaRucnoNakonIspada():
		return CekanjeRucnog{Od: s.IspadDo, Stanje: CekaNakonIspada}
	}
	return CekanjeRucnog{}
}
