// Stile dei manuali di Cadenza: lo stesso modello del manuale di StaffScore
// (a sua volta sul modello del manuale di Dorico), adattato al Markdown.
//
// La sorgente dei manuali è il Markdown in docs/MANUALE_*.md, lo stesso che
// l'app mostra nella pagina Aiuto. scripts/build-manuali.mjs lo converte con
// pandoc nel corpo Typst; qui si decide solo come appare: copertina, indice,
// titoli, riquadri, tabelle, immagini. Nei Markdown non serve nulla di Typst.

#let FONTI = ("Inter", "Noto Sans", "Noto Sans Symbols 2", "Noto Sans Math", "Noto Emoji")
#let INK = rgb("#1f1f1f")
#let GREY = rgb("#5a5a5a")
#let LIGHT = rgb("#bdbdbd")
// colore primario di Cadenza (--primary: 222 60% 28% in frontend/src/index.css)
#let BRAND = rgb("#1d3672")
#let LINK = rgb("#2c5d8a")
#let BAR = rgb("#e4e8f0")

// Usata dal corpo generato da pandoc per le righe orizzontali (---) del Markdown.
#let horizontalrule = block(above: 4mm, below: 4mm, line(length: 100%, stroke: 0.5pt + LIGHT))

// ---------- copertina ----------
// Come la copertina «Aurora» di StaffScore: icona, nome, titolo, uno scatto
// dell'app in un riquadro chiaro; in basso destinatari, prerequisiti e versione.
#let copertina(titolo: "", sottotitolo: none, destinatari: none, prerequisiti: none, piede: "") = page(margin: 0pt, header: none, footer: none, {
  set text(font: FONTI, fill: INK)
  place(top + left, rect(width: 100%, height: 100%, fill: gradient.linear(rgb("#f4f6fb"), rgb("#d9e1f0"), angle: 70deg)))
  place(top + left, rect(width: 100%, height: 8mm, fill: BRAND))
  place(top + left, dx: 24mm, dy: 28mm, box(width: 26mm, radius: 6mm, clip: true, image("/frontend/public/logo3.png", width: 26mm)))
  place(top + left, dx: 23mm, dy: 60mm, text(size: 52pt, weight: "bold", fill: BRAND, "Cadenza"))
  place(top + left, dx: 24mm, dy: 84mm, text(size: 24pt, weight: "medium", fill: rgb("#46608a"), titolo))
  if sottotitolo != none {
    place(top + left, dx: 24mm, dy: 97mm, box(width: 150mm, text(size: 11pt, fill: GREY, sottotitolo)))
  }
  place(top + left, dx: 62mm, dy: 116mm, box(radius: 5mm, fill: white.transparentize(45%), stroke: 1pt + white,
    inset: 3.5mm, box(radius: 3mm, clip: true, stroke: 0.4pt + rgb("#c8d0de"),
      image("/docs/screenshots/dashboard-overview.png", width: 128mm, height: 86mm, fit: "cover"))))
  let righe = ()
  if destinatari != none { righe.push(("Per chi", destinatari)) }
  if prerequisiti != none { righe.push(("Serve", prerequisiti)) }
  if righe.len() > 0 {
    place(top + left, dx: 24mm, dy: 232mm, box(width: 162mm, grid(columns: (20mm, 1fr), row-gutter: 2.2mm,
      ..righe.map(r => (text(size: 7.5pt, fill: GREY, upper(r.at(0))), text(size: 9pt, r.at(1)))).flatten())))
  }
  place(top + left, dx: 24mm, dy: 270mm, text(size: 10pt, weight: "medium", fill: rgb("#46608a"), piede))
})

// ---------- impaginazione generale ----------
#let manuale(titolo: "", versione: "", body) = {
  set document(title: "Cadenza – " + titolo, author: "Danilo Russo", keywords: ("Cadenza", "manuale"))
  set text(lang: "it", font: FONTI, size: 9.5pt, fill: INK, hyphenate: false)
  set par(leading: 0.6em, spacing: 1em, justify: false)

  // Livelli: il titolo del Markdown (#) diventa la copertina; ## è il capitolo
  // (pagina nuova, come i capitoli di StaffScore), ### la sezione, #### e
  // ##### sottosezioni.
  set heading(numbering: none)
  show heading.where(level: 1): it => block(text(size: 26pt, weight: "bold", fill: BRAND, it.body))
  show heading.where(level: 2): it => {
    pagebreak(weak: true)
    v(12mm)
    block(text(size: 22pt, weight: "bold", it.body))
    v(1mm)
    line(length: 30mm, stroke: 1.2pt + BRAND)
    v(4mm)
  }
  show heading.where(level: 3): it => block(above: 7mm, below: 3mm, sticky: true, text(size: 14pt, weight: "bold", it.body))
  show heading.where(level: 4): it => block(above: 5mm, below: 2.5mm, sticky: true, text(size: 11.5pt, weight: "bold", it.body))
  show heading.where(level: 5): it => block(above: 4mm, below: 2mm, sticky: true, text(size: 10pt, weight: "bold", it.body))
  show heading.where(level: 6): it => block(above: 3mm, below: 1.5mm, sticky: true, text(size: 9.5pt, weight: "bold", fill: GREY, it.body))

  set list(indent: 2mm, marker: text(fill: GREY, "•"), body-indent: 3mm, spacing: 1.6mm)
  set enum(numbering: n => text(weight: "bold", str(n) + "."), indent: 0mm, body-indent: 3mm, spacing: 2.4mm)
  show link: it => text(fill: LINK, it)
  show strong: set text(weight: "bold")
  show raw.where(block: false): it => box(fill: rgb("#eef0f4"), inset: (x: 0.8mm), outset: (y: 0.8mm), radius: 0.6mm,
    text(size: 8.5pt, it))
  show raw.where(block: true): it => block(width: 100%, fill: rgb("#f3f4f7"), inset: 3mm, radius: 1.5mm,
    text(size: 8pt, it))

  // Citazioni del Markdown (> …): i riquadri «Nota», «Attenzione», «Consiglio»
  // dei manuali. L'etichetta è già nel testo in grassetto, qui solo la forma.
  show quote.where(block: true): it => block(width: 100%, above: 3mm, below: 3mm, breakable: true,
    fill: BAR, inset: (x: 3.5mm, y: 2.5mm), radius: (right: 1.5mm),
    stroke: (left: 2pt + BRAND), it.body)

  // Tabelle: intestazione in grassetto su fondo chiaro, righe sottili; possono
  // proseguire alla pagina dopo (le figure di Typst non si spezzano da sole).
  show figure.where(kind: table): set block(breakable: true)
  show figure.where(kind: table): set align(left)
  set table(stroke: (x, y) => (bottom: 0.4pt + LIGHT, top: if y == 0 { 0.8pt + INK } else { none }),
    fill: (x, y) => if y == 0 { BAR }, inset: (x: 2mm, y: 1.6mm))
  show table: set text(size: 8.5pt)
  show table.cell.where(y: 0): set text(weight: "bold")

  // Immagini: bordo sottile e angoli arrotondati come gli scatti di StaffScore;
  // un'immagine non si spezza mai e non supera la larghezza del testo.
  show image: it => block(breakable: false, above: 3mm, below: 3mm,
    box(radius: 2mm, clip: true, stroke: 0.4pt + rgb("#c8c8c8"), it))
  set image(width: 100%)

  set page(paper: "a4", margin: (top: 26mm, bottom: 24mm, left: 20mm, right: 20mm),
    header: context {
      // capitolo e sezione della pagina, come in StaffScore; niente intestazione
      // sulla pagina che apre un capitolo
      let pg = here().page()
      let su(l) = query(heading.where(level: l)).filter(h => h.location().page() == pg)
      if su(2).len() > 0 { return }
      let cap = query(heading.where(level: 2).before(here()))
      if cap.len() == 0 { return }
      let sez-prima = query(heading.where(level: 3).before(here()))
      let sez = if su(3).len() > 0 { su(3).first() } else if sez-prima.len() > 0 { sez-prima.last() } else { none }
      set text(size: 8pt)
      cap.last().body
      if sez != none and sez.location().page() >= cap.last().location().page() { linebreak(); text(fill: GREY, sez.body) }
      v(-1.5mm)
      line(length: 100%, stroke: 0.5pt + INK)
    },
    footer: context align(center, {
      set text(size: 8pt)
      counter(page).display()
      linebreak()
      text(size: 7pt, fill: GREY, versione)
    }))
  body
}

// ---------- indice come in StaffScore: numeri di pagina a sinistra, nel colore del marchio ----------
#let indice() = {
  pagebreak(weak: true)
  place(top + left, dx: -2mm, dy: -26mm, line(length: 30mm, angle: 90deg, stroke: 0.8pt + BRAND))
  place(top + right, dx: 2mm, dy: -26mm, line(length: 30mm, angle: 90deg, stroke: 0.8pt + BRAND))
  pad(left: 9mm, text(size: 24pt, weight: "bold", "Indice"))
  v(8mm)
  show outline.entry: it => {
    let capitolo = it.level == 2
    let riga = grid(columns: (9mm, 1fr), column-gutter: 3mm,
      align(right, text(fill: BRAND, weight: if capitolo { "bold" } else { "regular" }, it.page())),
      text(fill: INK, weight: if capitolo { "bold" } else { "regular" }, it.body()))
    block(above: if capitolo { 4mm } else { 1.3mm }, below: 0mm, sticky: capitolo, link(it.element.location(), riga))
  }
  set text(size: 8.5pt)
  columns(2, gutter: 8mm, outline(title: none, depth: 3, target: heading.where(level: 2).or(heading.where(level: 3))))
}
