package service

import "gocop/internal/models"

// PotpisaoRukovoditeljPodrucja javlja je li akt branjenog područja
// potpisao rukovoditelj tog područja ili njegov zamjenik, a ne rukovoditelj
// sektora ili zamjenik u zamjeni (u.z.) za njega (Odluke (30. 11. 2026.)).
// Nacrt se ravna po predviđenom potpisniku. Ovjeren akt koji nije ovjeren
// u zamjeni ovjerio je nositelj funkcije, rukovoditelj područja. Ovjeren u
// zamjeni ravna se po dužnostima onoga tko ga je ovjerio: dužnost
// rukovoditelja ili zamjenika rukovoditelja područja akta, koja je
// vrijedila kad je akt ovjeren. Bez podataka o ovjeritelju odgovor je ne.
func PotpisaoRukovoditeljPodrucja(a *models.Akt, ovjeritelj *models.User) bool {
	if a == nil || !a.PotpisujePodrucje() {
		return false
	}
	if !a.Ovjeren() || !a.UZamjeni {
		return true
	}
	return ovjerioKaoRukovoditeljPodrucja(a, ovjeritelj)
}

// ovjerioKaoRukovoditeljPodrucja javlja je li onaj tko je akt ovjerio u
// zamjeni tada bio rukovoditelj ili zamjenik rukovoditelja područja akta
func ovjerioKaoRukovoditeljPodrucja(a *models.Akt, ovjeritelj *models.User) bool {
	if ovjeritelj == nil || a.OvjerenoAt == nil || ovjeritelj.ID.String() != a.OvjerioID {
		return false
	}
	for _, d := range ovjeritelj.Duties {
		if vrijediliKaoRukovoditeljPodrucja(d, a) {
			return true
		}
	}
	return false
}

// vrijediliKaoRukovoditeljPodrucja javlja je li dužnost rukovoditelja ili
// zamjenika rukovoditelja područja akta (uloge kao u razinaPodrucja)
// vrijedila u trenutku ovjere; gleda se vrijeme, a ne je li dužnost i danas
// aktivna, jer se kasnije može ugasiti
func vrijediliKaoRukovoditeljPodrucja(d models.Duty, a *models.Akt) bool {
	if d.Role != models.RoleAreaLeader && d.Role != models.RoleAreaDeputy {
		return false
	}
	kad := *a.OvjerenoAt
	return d.AreaID != nil && *d.AreaID == a.AreaID && !d.CreatedAt.After(kad) && (d.ExpiresAt == nil || d.ExpiresAt.After(kad))
}
