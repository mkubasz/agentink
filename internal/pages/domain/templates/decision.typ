// The decision page: options with a box each (the recommendation first), a
// line for "otherwise" and a sketch area (brief §4, DESIGN.md — "Leśny zielnik").
#import "lib.typ": *

#let (page, content, size) = inputs()
#show: doc => setup(page, size, doc)

// Zones need absolute lengths (their coordinates are read back in mm).
#let cw = size.w * 1mm - 28mm
#let otherwise-h = 30mm

#header(page, content)

#let choice = page.fields.find(f => f.id == "choice")

#section-label(content.ui.at("choice"))
#v(2mm)
#for (idx, opt) in choice.options.enumerate() {
  let rec = opt.at("recommended", default: false)
  let row = grid(
    columns: (9mm, 1fr), column-gutter: 3mm, row-gutter: 0pt, align: (center + top, left + top),
    zone(
      "choice-" + opt.key, "option", 8mm, 8mm,
      field: "choice", option: opt.key,
      stroke: if rec { 1.1pt + theme.primary } else { 0.9pt + theme.input },
    ),
    {
      text(font: heading-font, size: 12.5pt, weight: 700, fill: if rec { theme.primary } else { theme.foreground }, opt.key + ". ")
      text(font: body-font, size: 11.5pt, weight: if rec { 700 } else { 600 }, fill: theme.foreground, opt.label)
      if rec {
        h(2mm)
        pill(content.ui.at("recommended"))
      }
      let why = opt.at("why", default: "")
      let cost = opt.at("cost", default: "")
      if why != "" or cost != "" {
        linebreak()
        text(
          font: body-font, size: 9.5pt, weight: 400, fill: theme.muted-fg,
          why + if why != "" and cost != "" { " · " } else { "" } + if cost != "" { content.ui.at("cost") + ": " + cost } else { "" },
        )
      }
    },
  )
  if rec {
    box(
      width: 100%,
      fill: theme.card-rim,
      stroke: 0.75pt + theme.border,
      radius: 3.5pt,
      inset: (x: 2.5mm, y: 2.2mm),
      row,
    )
  } else {
    box(
      width: 100%,
      inset: (x: 2.5mm, y: 1.5mm),
      row,
    )
  }
  if idx + 1 < choice.options.len() {
    v(1mm)
    dotted-rule()
    v(1.5mm)
  }
}

#v(2.5mm)
#section-label(content.ui.at("otherwise") + ":")
#v(1mm)
#zone("otherwise", "field", cw, otherwise-h, field: "otherwise")

#v(2.5mm)
#section-label(content.ui.at("sketch") + ":")
#v(1mm)
#context {
  let y = here().position().y
  let h = calc.max(24mm, size.h * 1mm - 14mm - y - 1mm)
  zone("sketch", "field", cw, h, field: "sketch")
}
