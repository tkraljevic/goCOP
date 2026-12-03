package db

import "gocop/internal/adresabaze"

// TrajniUpis je adresabaze.TrajniUpis; na kraj adrese svake baze u koju
// program piše dodaje ga adresabaze.ZaPisanje. Potvrđen upis ne smije
// nestati ni kad se računalo sruši ili nestane struje, jer je ovjeren akt
// možda već poslan ili ispisan, a njegov broj ne smije dobiti drugi akt.
//
// Na Macu to vrijedi samo za pad sustava. Kvar baze spriječio bi već
// checkpoint_fullfsync(1), a gubitak upisa tek fullfsync(1). Oboje čeka
// odluku: s prvim su testovi trećinu do pola sporiji, a s drugim i sedam puta.
const TrajniUpis = adresabaze.TrajniUpis
