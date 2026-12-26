package models

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Čekanje ručnog očitanja (Odluke (19. 12. 2026.)): dok ručno očitanje ne
// potvrdi vrijednosti mjernog uređaja, one ne ulaze ni u prognozu ni u
// arhivu, a stranica letve, popis Očitanja i alati pokazuju zašto. Čekanje
// traje do idućeg ručnog očitanja i dok poslije njega ne stigne prvo
// preuzeto očitanje uređaja: tek tada je ispravak po tom ručnom upisan i
// unatrag. Poslije ispada i za potvrdu nove razlike čeka se najdulje
// RokCekanjaRucnogDana dana od zadnjeg ručnog očitanja (Odluke (22. 12.
// 2026.)), a razlika veća od NajveciIspravak čeka koliko god dugo.

// DrziPreuzimanjaDana je koliko dana računalo pamti svoja uspješna
// preuzimanja letve, po kojima zna je li rupa bila ispad uređaja: koliko i
// javna očitanja, da dokaz ispada ne nestane prije idućeg ručnog očitanja.
const DrziPreuzimanjaDana = 90

// RokCekanjaRucnogDana je koliko dana od zadnjeg pouzdanog ručnog očitanja
// vrijednosti mjernog uređaja najdulje čekaju novo ručno očitanje poslije
// ispada ili za potvrdu nove razlike. Ako na letvi nitko nije ručno očitao
// dulje od toga, ručnog očitanja tamo očito nema, pa se ne čeka: ni
// vrijednosti poslije ispada ne čekaju ručno očitanje, nego ulaze s
// dosadašnjim ispravkom (StanjeIspravka.BezRucnogDulje; Odluke (22. 12.
// 2026.)).
const RokCekanjaRucnogDana = 10

// StanjeCekanja kaže zašto vrijednosti mjernog uređaja čekaju ručno
// očitanje. Ime je i razlog retka u popisu kvarova programa.
type StanjeCekanja string

const (
	// NakonIspada: uređaj se javio poslije dokazanog ispada, a ispravak
	// od prije ispada čeka potvrdu (StanjeIspravka.CekaRucnoNakonIspada).
	NakonIspada StanjeCekanja = "nakon-ispada"
	// CekaDrugoRucno: zadnje ručno očitanje dalo je novu razliku prema
	// uređaju, koja čeka potvrdu drugim ručnim (StanjeIspravka.CekaPotvrdu).
	CekaDrugoRucno StanjeCekanja = "ceka-drugo-rucno"
	// RazlikaVecaOd150: ručno očitanje i uređaj razlikuju se za više od
	// NajveciIspravak (StanjeIspravka.PrevelikaRazlika).
	RazlikaVecaOd150 StanjeCekanja = "razlika-veca-od-150"
)

// JeCekanje javlja je li razlog retka popisa kvarova programa čekanje
// ručnog očitanja.
func JeCekanje(razlog string) bool {
	switch StanjeCekanja(razlog) {
	case NakonIspada, CekaDrugoRucno, RazlikaVecaOd150:
		return true
	}
	return false
}

// Napomena je kratka rečenica o stanju za popis kvarova programa i natpis
// izdvojenih sati.
func (s StanjeCekanja) Napomena() string {
	switch s {
	case NakonIspada:
		return "mjerni uređaj poslije ispada čeka ručno očitanje"
	case CekaDrugoRucno:
		return "razlika prema mjernom uređaju čeka drugo ručno očitanje"
	}
	return fmt.Sprintf("ručno očitanje i mjerni uređaj razlikuju se za više od %d cm", NajveciIspravak)
}

// CekanjeRucnog je razdoblje u kojem vrijednosti mjernog uređaja letve
// čekaju ručno očitanje: od očitanja u trenutku Od, zbog Stanje. Nula kad
// ništa ne čeka.
type CekanjeRucnog struct {
	Od     time.Time
	Stanje StanjeCekanja
	// NeSlazuSeOd je prvo od uzastopnih ručnih očitanja koja se s uređajem
	// ne slažu, a završavaju onim od kojega se čeka; nula kad ispred njega
	// takvih nema. Čekanje ne pomiče: treba samo računu prognoze, koji
	// između takvih ručnih ne uzima uređaj. Daje ga samo upit za račun
	// prognoze (ReadingRepository.CekanjeRucnogZaPrognozu).
	NeSlazuSeOd time.Time
}

// PrvoRucno je prvo ručno očitanje u nizu koji se s uređajem ne slaže: ono
// od kojega se čeka, ili NeSlazuSeOd kad takvih ima i ispred njega.
func (c CekanjeRucnog) PrvoRucno() time.Time {
	if !c.NeSlazuSeOd.IsZero() {
		return c.NeSlazuSeOd
	}
	return c.Od
}

// CekaRazliku javlja da čekanje traje zbog razlike ručnog očitanja i
// uređaja. Čekanje poslije ispada počinje od uređaja, a ne od ručnog.
func (c CekanjeRucnog) CekaRazliku() bool {
	return c.Stanje == CekaDrugoRucno || c.Stanje == RazlikaVecaOd150
}

// Ceka javlja čekaju li vrijednosti uređaja ručno očitanje.
func (c CekanjeRucnog) Ceka() bool { return !c.Od.IsZero() }

// GreskeCekanja su letve kojima se čekanje ručnog očitanja ne da pročitati,
// po ključu letve, uz grešku. Ostale letve uz tu grešku imaju svoje čekanje.
type GreskeCekanja map[string]error

func (g GreskeCekanja) Error() string {
	var dijelovi []string
	for _, letva := range slices.Sorted(maps.Keys(g)) {
		dijelovi = append(dijelovi, letva+": "+g[letva].Error())
	}
	return "čekanje ručnog očitanja se ne da pročitati: " + strings.Join(dijelovi, "; ")
}

// Unwrap daje greške letvi, za errors.Is.
func (g GreskeCekanja) Unwrap() []error {
	return slices.Collect(maps.Values(g))
}

// Recenica je ono što stranica letve, popis Očitanja i alati kažu o
// čekanju: zašto i dokle prognoza ne uzima vrijednosti uređaja. Prazno kad
// ništa ne čeka.
func (c CekanjeRucnog) Recenica() string {
	dok := " Dok ne stigne ručno očitanje, prognoza ne uzima vrijednosti uređaja."
	switch {
	case !c.Ceka():
		return ""
	case c.Stanje == NakonIspada:
		return "Mjerni uređaj javlja se od " + DanSat(c.Od) + " poslije ispada, a ispravak od prije ispada čeka potvrdu ručnim očitanjem." + dok
	case c.Stanje == CekaDrugoRucno:
		return "Zadnje ručno očitanje dalo je novu razliku prema mjernom uređaju, a ona čeka potvrdu drugim ručnim očitanjem." +
			" Dok ne stigne drugo ručno očitanje, prognoza ne uzima vrijednosti uređaja." + OznakaZavrsava
	}
	return fmt.Sprintf("Ručno očitanje i mjerni uređaj razlikuju se za više od %d cm.", NajveciIspravak) +
		" Dok se opet ne slože, prognoza ne uzima vrijednosti uređaja." + OznakaZavrsava
}

// OznakaZavrsava kaže da razlika prema uređaju prestaje čekati i kad je
// operater označi kao kvar: ručno iz kvara koji je prepoznao samo program i
// dalje čeka drugo ručno (Odluke (23. 12. 2026.)).
const OznakaZavrsava = " Čekanje završava i kad se označi da je uređaj tada bio u kvaru."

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
		return CekanjeRucnog{Od: od, Stanje: RazlikaVecaOd150}
	case s.CekaPotvrdu():
		return CekanjeRucnog{Od: od, Stanje: CekaDrugoRucno}
	case s.CekaRucnoNakonIspada() && !s.CekaOd.IsZero():
		return CekanjeRucnog{Od: s.CekaOd, Stanje: NakonIspada}
	case s.CekaRucnoNakonIspada():
		return CekanjeRucnog{Od: s.IspadDo, Stanje: NakonIspada}
	}
	return CekanjeRucnog{}
}
