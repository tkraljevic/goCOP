package models

import "strconv"

// UzBrojHR bira oblik riječi uz broj po hrvatskoj sklonidbi: 1 vrijednost,
// 2 vrijednosti, 5 vrijednosti, ali 11 vrijednosti i 21 vrijednost. Oblik
// može nositi i glagol koji se slaže s brojem („letva čeka”, „letve čekaju”,
// „letvi čeka”). Bez toga na stranici piše „21 očitanja” ili „2 ispravaka”.
// Isto pravilo koriste predlošci (uzBroj) i poruke u Go kodu.
func UzBrojHR(n int, jednina, dvojina, mnozina string) string {
	if n < 0 {
		n = -n
	}
	if n%100 >= 11 && n%100 <= 14 {
		return mnozina
	}
	switch n % 10 {
	case 1:
		return jednina
	case 2, 3, 4:
		return dvojina
	}
	return mnozina
}

// IzostavljenoKaoKvar je rečenica uz najviši i najniži vodostaj iz očitanja
// kad su neka očitanja izostavljena kao kvar mjernog uređaja: „Izostavljeno
// je 12 očitanja koja su kvar mjernog uređaja.” Najmanje znači da je broj
// donja granica („najmanje 50”). Prazno kad nije nijedno.
func IzostavljenoKaoKvar(n int, najmanje bool) string {
	if n <= 0 {
		return ""
	}
	broj := strconv.Itoa(n)
	if najmanje {
		broj = "najmanje " + broj
	}
	return UzBrojHR(n, "Izostavljeno je "+broj+" očitanje koje je",
		"Izostavljena su "+broj+" očitanja koja su",
		"Izostavljeno je "+broj+" očitanja koja su") + " kvar mjernog uređaja."
}

// IzostavljenoKaoCekanje je rečenica uz najviši i najniži vodostaj iz
// očitanja kad su neka izostavljena jer čekaju ručno očitanje
// (CekanjeRucnog): „Izostavljena su 3 očitanja koja čekaju ručno
// očitanje.” Najmanje i prazno kao kod IzostavljenoKaoKvar.
func IzostavljenoKaoCekanje(n int, najmanje bool) string {
	if n <= 0 {
		return ""
	}
	broj := strconv.Itoa(n)
	if najmanje {
		broj = "najmanje " + broj
	}
	return UzBrojHR(n, "Izostavljeno je "+broj+" očitanje koje čeka",
		"Izostavljena su "+broj+" očitanja koja čekaju",
		"Izostavljeno je "+broj+" očitanja koja čekaju") + " ručno očitanje."
}
