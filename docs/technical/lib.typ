// Shared layout helpers for the AgentInk technical documentation.
#let ink = rgb("#2f3b25")
#let accent = rgb("#7a5c1e")
#let paper = rgb("#f6f1e3")
#let rule = rgb("#c9bf9f")

#let setup(doc) = {
  set page(paper: "a4", margin: (x: 2.3cm, top: 2.4cm, bottom: 2.4cm),
    footer: context [
      #set text(8.5pt, fill: luma(110))
      AgentInk · #counter(page).display() #h(1fr) 2026-12-22
    ])
  set text(font: "Liberation Sans", size: 10.5pt, fill: luma(20))
  set par(justify: false, leading: 0.78em, spacing: 1.25em)
  set list(spacing: 0.85em, indent: 6pt, body-indent: 7pt)
  set enum(spacing: 0.85em)
  show raw: set text(font: "DejaVu Sans Mono", size: 9pt)
  show raw.where(block: false): set text(fill: rgb("#4a3a10"))
  set heading(numbering: (..n) => if n.pos().len() <= 2 { numbering("1.1", ..n) })
  show heading.where(level: 1): it => {
    pagebreak(weak: true)
    v(4pt)
    text(22pt, weight: "bold", fill: ink, it)
    v(-4pt)
    line(length: 100%, stroke: 1.2pt + accent)
    v(10pt)
  }
  show heading.where(level: 2): it => {
    v(14pt)
    text(14pt, weight: "bold", fill: ink, it)
    v(4pt)
  }
  show heading.where(level: 3): it => {
    v(8pt)
    text(11pt, weight: "bold", fill: accent, it)
    v(1pt)
  }
  doc
}

// Table with a restrained look; first row is the header.
#let tbl(cols, ..cells) = {
  set text(9.2pt)
  let n = cols.len()
  block(breakable: false, table(columns: cols, stroke: 0.4pt + rule, inset: 6pt,
    fill: (_, y) => if y == 0 { paper } else if calc.odd(y) { none } else { luma(247) },
    ..cells.pos().enumerate().map(((i, c)) => if i < n { strong(c) } else { c })))
}

#let note(title, body) = block(width: 100%, fill: paper, stroke: (left: 2pt + accent),
  inset: 9pt, radius: 2pt, [#strong(title) \ #body])

// Vertical chain of boxes joined with arrows.
#let flow(..steps) = {
  let items = steps.pos()
  let out = ()
  for (i, s) in items.enumerate() {
    out.push(box(fill: paper, stroke: 0.6pt + accent, radius: 3pt, inset: 7pt, width: 100%,
      [#text(fill: accent, weight: "bold")[#(i + 1).] #h(4pt) #s]))
    if i < items.len() - 1 { out.push(align(center, text(11pt, fill: accent, sym.arrow.b))) }
  }
  block(breakable: false, stack(spacing: 3pt, ..out))
}

// A labelled layer: title column + boxes.
#let layer(title, ..parts) = block(breakable: false, grid(columns: (70pt, 1fr), gutter: 6pt,
  grid.cell(fill: ink, inset: 6pt, align: horizon, text(8pt, fill: white, weight: "bold", title)),
  grid(columns: parts.pos().len() * (1fr,), gutter: 5pt,
    ..parts.pos().map(p => box(fill: paper, stroke: 0.5pt + rule, radius: 3pt, inset: 5pt, width: 100%, text(8pt, p))))))
