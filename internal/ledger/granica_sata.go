package ledger

import "time"

// NajviseIzaPrethodne je koliko prethodna verzija zapisa smije biti ispred
// sata, a da nova verzija i odluka o njoj ipak stanu iza nje. Pokriva krivu
// vremensku zonu. Iza verzije iz daljeg vremena nova dobije današnju oznaku:
// inače je druga računala ne bi primila dok to vrijeme ne dođe. Odluka o
// pravima takvog zapisa ne potpisuje se.
const NajviseIzaPrethodne = 24 * time.Hour
