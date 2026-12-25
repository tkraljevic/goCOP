package models

import "github.com/google/uuid"

// ZapisIzObrasca je oznaka zapisa koji nastaje iz jednog otvorenog obrasca
// (UUID v5). Obrazac pri otvaranju dobije jednokratnu oznaku, pa isti obrazac
// poslan dvaput daje istu oznaku zapisa i upiše se jednom. Dva obrasca s istim
// brojkama nose različite oznake i ostaju dva zapisa. Osoba ulazi u oznaku da
// nitko obrascem ne pogodi tuđi zapis.
func ZapisIzObrasca(vrsta, osobaID, oznaka string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("gocop:obrazac:"+vrsta+"|"+osobaID+"|"+oznaka))
}
