package web

import "gocop/internal/models"

// Vodi li se vrsta prazno i napunjeno može se u katalogu promijeniti između
// dvije inventure, ili dok je obrazac inventure otvoren. Ono što je
// prebrojano po starom tada treba pokazati u recima kakvi su sada.

// obliciInventure su oblici za koje obrazac inventure može imati polja, po
// starom ili po novom
var obliciInventure = []string{models.OblikOsnovni, models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno}

// vodeSeUStavkama kaže kako se vode vrste u stavkama inventure: svaka ima
// oblike u kojima joj inventura ima retke
func vodeSeUStavkama(stavke []models.PopisnaStavka) map[string]models.VrstaSredstva {
	out := map[string]models.VrstaSredstva{}
	for _, st := range stavke {
		v := out[st.VrstaID]
		if st.Oblik != models.OblikOsnovni {
			v.Oblici = append(v.Oblici, st.Oblik)
		}
		out[st.VrstaID] = v
	}
	return out
}

// prebrojanoPrije je prebrojano na prošloj inventuri po recima inventure p
// (ključ "vrsta|oblik"); prazno kad prošle nema
func prebrojanoPrije(p, prosla *models.Popis) map[string]float64 {
	out := map[string]float64{}
	if prosla == nil {
		return out
	}
	vode := vodeSeUStavkama(p.Stavke)
	for _, st := range prosla.Stavke {
		out[st.VrstaID+"|"+vode[st.VrstaID].VodiKao(st.Oblik)] += st.Utvrdjeno
	}
	return out
}

// uRetkeInventure prenosi upisano u polja kakva obrazac ima sada: prebrojano
// bez oblika u polje za prazno, a prazno i napunjeno u jedno polje, zbrojeno.
// Bez toga bi polje ostalo prazno, a zaključenje bi zalihu knjižilo kao nulu.
func (u *upisaniBrojevi) uRetkeInventure(stavke []models.PopisnaStavka) {
	for vrsta, v := range vodeSeUStavkama(stavke) {
		for _, o := range obliciInventure {
			staro, novo := vrsta+":"+o, vrsta+":"+v.VodiKao(o)
			if staro != novo {
				u.prenesi("u:"+staro, "u:"+novo, zbrojiUpisano)
				u.prenesi("n:"+staro, "n:"+novo, spojiNapomene)
			}
		}
	}
}

// prenesi seli upisano iz jednog polja u drugo, s oznakom da je neispravno.
// Kad je u drugome već nešto upisano, spoji kaže što piše u njemu.
func (u *upisaniBrojevi) prenesi(iz, uPolje string, spoji func(a, b string) string) {
	v := u.Upisano[iz]
	if v == "" {
		return
	}
	if prije := u.Upisano[uPolje]; prije != "" {
		v = spoji(prije, v)
	}
	u.Upisano[uPolje] = v
	if u.Neispravno[iz] {
		u.Neispravno[uPolje] = true
	}
	delete(u.Upisano, iz)
	delete(u.Neispravno, iz)
}

// spojiNapomene spaja dvije napomene; ista se ne ponavlja
func spojiNapomene(a, b string) string {
	if a == b {
		return a
	}
	return a + "; " + b
}

// zbrojiUpisano zbraja dvije upisane količine. Kad jedna nije dobra, ostaju
// obje kako su upisane, da se vidi što treba ispraviti.
func zbrojiUpisano(a, b string) string {
	x, broj := parseBroj(a)
	y, iBroj := parseBroj(b)
	if !broj || !iBroj || x < 0 || y < 0 {
		return a + " + " + b
	}
	return kolicinaHR(x + y)
}
