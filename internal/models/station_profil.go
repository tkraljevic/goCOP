package models

import "strings"

// BaltikUTrst je razlika mađarskog baltičkog sustava i Trsta: kota u Trstu
// je baltička (mBf) uvećana za 0,675 m. Provjereno na Letenyeu i Goričanu,
// koji stoje jedan preko puta drugoga (0,66 m).
const BaltikUTrst = 0.675

// JeAkumulacija kaže je li postaja razina akumulacije uz branu (HEP-ova
// gornja voda brane): vrijednost joj je kota nad morem u cm, ne vodostaj, pa
// kotu nule namjerno nema.
func (st Station) JeAkumulacija() bool { return strings.HasPrefix(st.Code, "gvb-") }

// KotaNuleTrst je kota nule letve u Trstu, kako je crta uzdužni profil:
// upisana u Trstu ili baltička u sustavu mBf preračunata u Trst. Razini
// akumulacije nula je razina mora. Bez takve kote letva ne ide na profil.
func (st Station) KotaNuleTrst() (float64, bool) {
	switch {
	case st.JeAkumulacija():
		return 0, true
	case st.ZeroDatum != nil:
		return *st.ZeroDatum, true
	case st.ZeroDatumBaltic != nil && strings.Contains(st.ZeroDatumBalticSystem, "mBf"):
		return *st.ZeroDatumBaltic + BaltikUTrst, true
	}
	return 0, false
}
