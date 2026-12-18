package prognoza

import "slices"

// LetvaUlaziUPrognozu javlja čita li prognoza očitanja letve: račun ili ulaz
// satnog lanca s rezervama, cilj ili ulaz dnevnog modela s rezervama,
// rekonstrukcija iz susjeda, zamjena ulaza, druga obala, prenesena prognoza
// i model ispuštanja elektrana. Samo na takvoj
// letvi operater označava kvar mjernog uređaja (Odluke (18. 12. 2026.)).
func LetvaUlaziUPrognozu(letva string) bool { return letvePrognoze()[letva] }

// letvePrognoze su šifre svih letvi koje prognoza čita. Dnevni model smije
// dobiti ulaze iz zapisa (CiljeviDnevnog), pa se popis slaže pri svakom
// pitanju.
func letvePrognoze() map[string]bool {
	out := map[string]bool{}
	for _, l := range slices.Concat(letveLanca(), letveDnevnog(), letveZamjena(), letveZamjenaUlaza(), letvePrenesenih(), letveOperatera()) {
		out[sifraLetve(l)] = true
	}
	return out
}

// letveLanca su računi i ulazi satnog lanca, s odvojenim računima i
// rezervama.
func letveLanca() []string {
	racuni := slices.Clone(OdvojeniRacuni)
	for _, t := range Tokovi {
		racuni = append(racuni, t.Racuni...)
	}
	var out []string
	for _, r := range racuni {
		out = append(append(out, r.Letva), r.Ulazi...)
	}
	return append(out, letveRezervi(Rezerve)...)
}

// letveDnevnog su ciljevi i ulazi dnevnog modela, s rezervama i rezervama
// Budimpešte.
func letveDnevnog() []string {
	out := slices.Clone(RezerveBudimpeste)
	for _, c := range CiljeviDnevnog() {
		for _, in := range c.Inacice() {
			out = append(append(out, in.Letva), in.Ulazi...)
		}
	}
	return append(out, letveRezervi(DnevneRezerve)...)
}

// letveRezervi su letve s rezervama i ulazi svih rezervi.
func letveRezervi(rezerve map[string][][]string) []string {
	var out []string
	for l, inacice := range rezerve {
		out = append(out, l)
		for _, ulazi := range inacice {
			out = append(out, ulazi...)
		}
	}
	return out
}

// letveZamjena su letve s rekonstrukcijom iz susjeda, njihovi susjedi i
// parovi obala.
func letveZamjena() []string {
	var out []string
	for l, susjedi := range Rekonstrukcije {
		out = append(out, l)
		for _, s := range susjedi {
			out = append(out, s.Letva)
		}
	}
	for _, par := range ParoviObala {
		out = append(out, par[0], par[1])
	}
	return out
}

// letvePrenesenih su letve s prenesenom prognozom i letve s kojih se
// prenosi.
func letvePrenesenih() []string {
	var out []string
	for _, p := range PreneseneLetve {
		out = append(append(out, p.Letva), p.Izvori...)
	}
	return out
}

// letveOperatera su elektrane s modelom ispuštanja, njihove uzvodne
// elektrane i letve razine akumulacije.
func letveOperatera() []string {
	var out []string
	for _, o := range Operateri {
		out = append(append(out, o.Letva, o.Razina), o.Ulazi...)
	}
	return out
}

// letveZamjenaUlaza su letve sa zamjenom ulaza i letve od kojih se zamjena
// slaže.
func letveZamjenaUlaza() []string {
	var out []string
	for l, z := range ZamjeneUlaza {
		out = append(out, l)
		for _, nacin := range z.Nacini {
			for _, d := range nacin {
				out = append(out, d.Letva)
			}
		}
	}
	return out
}
