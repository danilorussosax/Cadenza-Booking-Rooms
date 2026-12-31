#import "metadati.typ": progetto
#import "stile.typ": *
#import "copertina.typ": copertina

#set document(title: progetto.titolo + " | " + progetto.sottotitolo)
#set text(lang: "it", font: font-testo, size: 11.5pt, fill: inchiostro)
#set par(leading: 6pt, spacing: 11pt, justify: false)
#set heading(numbering: none)

#show heading.where(level: 1): it => {
  set block(above: 0pt, below: 0pt)
  text(font: font-titoli, size: 37pt, weight: "semibold", it)
}
#copertina()

#set page(
  "a4",
  fill: carta,
  margin: (x: 17mm, top: 24mm, bottom: 23mm),
  header: intestazione,
  footer: piede,
  header-ascent: 27%,
  footer-descent: 18%,
)

#include "capitoli/01-sintesi.typ"
#pagebreak()
#include "capitoli/02-architettura.typ"
#pagebreak()
#include "capitoli/03-stack.typ"
#pagebreak()
#include "capitoli/04-tenancy.typ"
#pagebreak()
#include "capitoli/05-prenotazioni.typ"
#pagebreak()
#include "capitoli/06-monte-ore.typ"
#pagebreak()
#include "capitoli/07-elaborazione.typ"
#pagebreak()
#include "capitoli/08-infrastruttura.typ"
#pagebreak()
#include "capitoli/09-scalabilita.typ"
#pagebreak()
#include "capitoli/10-evoluzione.typ"
#pagebreak()
#include "capitoli/11-pilota.typ"
#pagebreak()
#include "capitoli/12-riferimenti.typ"
