#let titolo-righe = ("Cadenza", "Cloud 2.0")

#let progetto = (
  titolo: titolo-righe.join(" "),
  titolo-righe: titolo-righe,
  sottotitolo: "Architettura, stack e scalabilità",
  descrizione-copertina: ("Architettura software, stack tecnologico", "e scalabilità multi-istituto"),
  branch: "rewrite/go-v2",
  commit: "f2e5117e56ca15ff2e2b9847f7bd00773a8c027c",
  data: "23 dicembre 2026",
  repository: "https://github.com/danilorussosax/Cadenza-Booking-Rooms",
)

#let link-commit = progetto.repository + "/commit/" + progetto.commit

#let link-file(percorso) = {
  progetto.repository + "/blob/" + progetto.commit + "/" + percorso
}
