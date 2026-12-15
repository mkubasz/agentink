// Shared pieces of every AgentInk page (ADR 0006, DESIGN.md — "Leśny zielnik").
// The page document and content come in as JSON through sys.inputs; nothing here
// concatenates agent text into Typst source.

#let inputs() = (
  page: json(bytes(sys.inputs.page)),
  content: json(bytes(sys.inputs.content)),
  size: json(bytes(sys.inputs.size)),
)

// Palette tokens from DESIGN.md ("Leśny zielnik", shared with unbrainrot-app).
// Fiducials, QR and answer-zone interiors remain pure black/white for OCR.
#let theme = (
  primary: rgb("#3d5c2b"),
  primary-fg: rgb("#fbf7ea"),
  secondary: rgb("#b3c888"),
  secondary-fg: rgb("#1f2713"),
  agent: rgb("#56467f"),
  agent-soft: rgb("#e4dbee"),
  attention: rgb("#f5ddd5"),
  attention-border: rgb("#cf9686"),
  destructive: rgb("#96311f"),
  destructive-fg: rgb("#fff8f2"),
  background: rgb("#f8f3e6"),
  foreground: rgb("#2c2a1d"),
  card: rgb("#ecdfbd"),
  card-rim: rgb("#fdf9ec"),
  muted: rgb("#dccca0"),
  muted-fg: rgb("#4f4932"),
  border: rgb("#c4ae7c"),
  input: rgb("#7a6640"),
  rule: rgb("#7a6640").transparentize(40%),
)

#let heading-font = "Vollkorn"
#let body-font = "Nunito"
#let hand = "Caveat"
#let mono = "DejaVu Sans Mono"

// Botanical sprig from DESIGN.md in primary moss (#3d5c2b).
#let sprig(size: 5.5mm) = image(
  bytes(
    "<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'>"
    + "<path d='M4.5 21.5Q8 11 18.5 5' fill='none' stroke='#3d5c2b' stroke-width='1.3' stroke-linecap='round'/>"
    + "<path fill='#3d5c2b' d='M6.2 17.5Q7.2 13.8 3.3 12.0Q2.6 16.2 6.2 17.5zM7.1 15.8Q10.1 18.2 13.3 15.3Q9.7 13.0 7.1 15.8zM9.1 13.0Q10.7 9.8 7.4 7.4Q6.0 11.1 9.1 13.0zM10.3 11.5Q12.6 14.2 16.1 12.1Q13.2 9.3 10.3 11.5zM12.8 9.0Q14.7 6.6 12.3 4.0Q10.5 7.0 12.8 9.0zM14.4 7.7Q15.9 10.4 19.2 9.2Q17.2 6.4 14.4 7.7zM17.9 5.4Q20.8 6.0 22.2 2.9Q18.8 2.5 17.9 5.4z'/>"
    + "</svg>",
  ),
  width: size,
  height: size,
)

#let dotted-rule(color: theme.rule, thickness: 0.85pt) = line(
  length: 100%,
  stroke: (paint: color, thickness: thickness, dash: "dotted"),
)

// Status pill (Zasada Kropki i Ramki + Zasada Szałwii): full radius, no border.
#let pill(label, fill: theme.secondary, ink: theme.secondary-fg) = box(
  fill: fill,
  inset: (x: 2.2mm, y: 0.7mm),
  radius: 99pt,
  baseline: 12%,
  text(font: body-font, size: 8pt, weight: 700, fill: ink, label),
)

// zone marks an answer area: a crisp white box the owner writes in, and a
// metadata record `typst eval` reads back as its coordinates in mm (zones.json).
#let zone(id, kind, w, h, field: none, option: none, stroke: 0.9pt + theme.input, fill: white, body: none) = box(
  width: w, height: h, stroke: stroke, fill: fill, inset: 0pt, radius: 2.5pt,
  {
    context {
      let pos = here().position()
      let z = (zone: id, kind: kind, page: pos.page, x: pos.x.mm(), y: pos.y.mm(), w: w.mm(), h: h.mm())
      if field != none { z.insert("field", field) }
      if option != none { z.insert("option", option) }
      [#metadata(z) #label("zone-" + id)]
    }
    if body != none { body }
  },
)

// fiducials are four filled black squares the worker aligns on, in the white
// paper margins (drawn as the page background, so they never meet the content).
#let fiducials(size: 6mm, inset: 5mm) = {
  let mark(id, ..args) = place(..args, zone(id, "fiducial", size, size, stroke: none, fill: none, body: rect(width: size, height: size, fill: black, stroke: none)))
  mark("mark-tl", top + left, dx: inset, dy: inset)
  mark("mark-tr", top + right, dx: -inset, dy: inset)
  mark("mark-bl", bottom + left, dx: inset, dy: -inset)
  mark("mark-br", bottom + right, dx: -inset, dy: -inset)
}

// qr draws the module matrix the hub computed (rows of "0"/"1") in pure B/W.
#let qr(modules, size: 20mm) = {
  let n = modules.len()
  let m = size / n
  zone("qr", "qr", size, size, stroke: none, fill: white, body: grid(
    columns: (m,) * n, rows: (m,) * n, gutter: 0pt,
    ..modules.map(row => row.clusters().map(c => rect(width: m, height: m, fill: if c == "1" { black } else { white }, stroke: none))).flatten(),
  ))
}

// setup sets the page to the device's size and "Leśny zielnik" typography; the
// outer margin stays pure white for zero e-ink dithering around fiducials/QR.
#let setup(pg, size, doc) = {
  set page(
    width: size.w * 1mm, height: size.h * 1mm,
    fill: white,
    margin: (x: 14mm, top: 14mm, bottom: 14mm),
    background: fiducials(),
    footer: align(center, text(size: 7.5pt, font: mono, fill: theme.muted-fg)[#pg.qr.payload]),
  )
  set text(font: body-font, weight: 400, size: 10.5pt, fill: theme.foreground, lang: "pl", number-type: "lining")
  set par(leading: 0.5em, spacing: 0.55em)
  doc
}

// section-label renders a small Vollkorn section title above an answer area.
#let section-label(label) = text(font: heading-font, size: 10.5pt, weight: 700, fill: theme.muted-fg, label)

// header: sprig + Vollkorn title, metadata line and optional critical callout on
// the left, QR on the right, followed by a dotted rule and flat context sheet.
#let header(page, content) = {
  let body = content.at("body", default: "")
  grid(
    columns: (1fr, 22mm), column-gutter: 4mm, align: (left + top, right + top),
    {
      grid(
        columns: (6mm, 1fr), column-gutter: 2mm, align: (left + top, left + top),
        pad(top: 0.8mm, sprig(size: 5.5mm)),
        text(font: heading-font, size: 18.5pt, weight: 700, fill: theme.foreground, page.title),
      )
      v(1.2mm)
      text(size: 7.5pt, font: mono, fill: theme.muted-fg)[#page.kind · #page.question_id · rev #page.question_rev]
      if content.at("critical", default: false) {
        v(2mm)
        box(
          width: 100%,
          fill: theme.attention,
          stroke: 0.8pt + theme.attention-border,
          radius: 3pt,
          inset: (x: 2.5mm, y: 1.5mm),
          text(size: 8.5pt, font: body-font, weight: 700, fill: theme.destructive)[KRYTYCZNE — liczy się tylko stempel],
        )
      }
    },
    qr(page.qr.modules, size: 22mm),
  )
  v(2.5mm)
  dotted-rule(color: theme.input, thickness: 0.9pt)
  if body != "" {
    v(3mm)
    box(
      width: 100%,
      fill: theme.background,
      stroke: 0.75pt + theme.border,
      radius: 3.5pt,
      inset: (x: 3.5mm, y: 2.5mm),
      text(font: body-font, size: 10.5pt, weight: 400, fill: theme.foreground, body),
    )
  }
  v(4mm)
}
