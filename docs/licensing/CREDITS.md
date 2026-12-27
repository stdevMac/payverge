# Media credits

This file covers the images, icons and fonts in the repository. Code
dependencies are listed in `THIRD_PARTY_LICENSES.md`. The required
attributions are in the root `NOTICE`. The Payverge name and logo fall under
`TRADEMARKS.md`.

Each entry has one of three statuses:

- **Licensed.** The terms are known and the licence text ships with the
  files.
- **Project-made.** Produced for Payverge, as screenshots of its own UI, as
  illustrations drawn in code, or generated with an image model by the
  maintainer. Shipped under the project's terms.
- **To confirm.** Nobody has recorded where the file came from. The
  maintainer has to confirm the source and licence, or replace the file,
  before the public release.

## Fonts: licensed

Every bundled font is under the SIL Open Font License 1.1, with an `OFL.txt`
beside it that names its copyright holder:

- `frontend/public/fonts/dm-sans/`
- `frontend/public/fonts/dm-serif-display/`
- `frontend/public/fonts/print/*`: Noto Sans/Serif CJK, Noto Sans Hebrew,
  Noto Sans Arabic, Noto Naskh Arabic, Oswald, EB Garamond and Cormorant
  Garamond
- `site/assets/fonts/`: latin subsets of DM Sans and DM Serif Display for the
  payverge.io landing page

The fonts stay under the OFL and are not relicensed under Apache-2.0. The
backend renders text with Go Bold (`golang.org/x/image/font/gofont`, BSD-3),
which `THIRD_PARTY_LICENSES.md` covers with its module.

## Payverge brand assets

Logo, favicons and app icons, plus the
landing page's copies under `site/assets/` (`logo.svg`, `favicon.ico`,
`apple-touch-icon.png`) and its project-made social image `og-image.png`
(source `site/tools/og-image.html`). These are marks, not Apache-2.0 content.
See `TRADEMARKS.md`.

## Third-party marks: trademarks of their owners

| Files | Content |
| --- | --- |
| `frontend/public/images/plugins/{stripe,paypal,mercadopago,telegram,trustpilot}-logo.png`, `mercadopago.png`, `usdc*.png` | Provider and token logos, used to identify integrations |
| `frontend/src/components/legal-brand-icons/GoogleG.tsx` | The Google "G" mark on the Google sign-in buttons, used unmodified as Google's sign-in branding guidelines require (<https://developers.google.com/identity/branding-guidelines>). |
| `frontend/public/images/provider-icons/*.svg` | Hand-drawn badges (brand colour plus initials) for Careem, Deliveroo, DoorDash, OpenTable, PedidosYa, Rappi, Resy, Talabat, Uber Eats and Zomato. They are not the companies' real logos, but they use those companies' names. |

The other files in `images/plugins/` are project-made illustrations for
Payverge's own plugins: `cross-chain*`, `cross_chain_payment-logo`,
`daily*`, `weekly*`.

## Demo restaurant photos: licensed

The demo restaurants use real photographs from Wikimedia Commons and Flickr,
under `backend/internal/demo/assets/`. Payverge cropped, resized and
recompressed all of them, adjusted the brightness of some, and added the offer
text to the promo tile. They keep the licence listed here and are not
relicensed under Apache-2.0. The two CC BY-SA photos stay under CC BY-SA 4.0,
including Payverge's edited copies. The photographers and the places shown do
not endorse Payverge. Sources and licences were checked on 2026-12-27.

| Files | Photo | Author | Licence |
| --- | --- | --- | --- |
| `carta/provoleta.jpg` | [la fusta provoleta](https://www.flickr.com/photos/49215102@N00/5077169002) | goodiesfirst | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/empanadas.jpg` | [Empanadas Criollas de Carne](https://www.flickr.com/photos/22662305@N04/3476357687) | jlastras | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/mollejas.jpg` | [Mollejas a la parilla en La Línea de la Concepción, Andalucía, España](https://commons.wikimedia.org/wiki/File:Mollejas_a_la_parilla_en_La_L%C3%ADnea_de_la_Concepci%C3%B3n,_Andaluc%C3%ADa,_Espa%C3%B1a.jpg) | Cabeza2000 | [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/) |
| `carta/choripan.jpg` | [Choripan](https://www.flickr.com/photos/83821062@N03/7675616178) | somarmairim | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/bife-de-chorizo.jpg` | [Bife de chorizo (3)](https://commons.wikimedia.org/wiki/File:Bife_de_chorizo_(3).jpg) | Marcelo Teson from Los Angeles, CA, USA | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/ojo-de-bife.jpg` | [Grilling steaks food dinner](https://commons.wikimedia.org/wiki/File:Grilling_steaks_food_dinner.jpg) | Jon Sullivan | Public domain |
| `carta/asado-de-tira.jpg` | [Two pieces of grilled short ribs served on a plate, 2007](https://commons.wikimedia.org/wiki/File:Two_pieces_of_grilled_short_ribs_served_on_a_plate,_2007.jpg) | Marcelo Teson from Los Angeles, CA, USA | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/entrana.jpg` | [DoubleCutSkirtSteak (8325602302)](https://commons.wikimedia.org/wiki/File:DoubleCutSkirtSteak_(8325602302).jpg) | H. Alexander Talbot | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/matambrito.jpg` | [Matambre](https://www.flickr.com/photos/40164909@N00/4990261122) | sbassi | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/parrillada.jpg` | [Parrillada](https://www.flickr.com/photos/31018257@N00/3899322039) | Diego3336 | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/milanesa-napolitana.jpg`, `promos/offer-almuerzo-15.jpg` | [IMG_6516](https://www.flickr.com/photos/51848768@N02/6333105736) | Los viajes del Cangrejo | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `carta/sorrentinos.jpg` | [BottoniPasta](https://commons.wikimedia.org/wiki/File:BottoniPasta.jpg) | AnticoMu90 | [CC0](https://creativecommons.org/publicdomain/zero/1.0/) |
| `carta/flan-casero.jpg` | [Crème Caramel (Caramel Custard)](https://commons.wikimedia.org/wiki/File:Cr%C3%A8me_Caramel_(Caramel_Custard).jpg) | Donvikro | [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/) |
| `carta/malbec.jpg` | [Outdoor wine dinner (Unsplash)](https://commons.wikimedia.org/wiki/File:Outdoor_wine_dinner_(Unsplash).jpg) | Serge Esteve sce767 | [CC0](https://creativecommons.org/publicdomain/zero/1.0/) |
| `venues/parrilla-quebracho-azul-hero.jpg` | [Parrillada](https://www.flickr.com/photos/38469672@N00/3439228651) | Wagner T. Cassimiro 'Aranha' | [CC BY 2.0](https://creativecommons.org/licenses/by/2.0/) |
| `venues/bodegon-mesa-larga-hero.jpg` | [Restaurante Zum Edelweiss, Libertad 431](https://commons.wikimedia.org/wiki/File:Restaurante_Zum_Edelweiss,_Libertad_431.jpg) | Roberto Fiadone | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) |

## Project-made images

| Files | Source |
| --- | --- |
| `frontend/public/marketing-examples/*.jpg` (2) | Generated with Google Gemini (the files carry C2PA `trainedAlgorithmicMedia` metadata). |
| `frontend/public/onboarding/analytics.webp` (1) | Screenshot of the Payverge UI. |
| `frontend/public/images/allergens/*.svg` (14 EU allergen icons) | Hand-written SVG in this repository (a coloured disc with a simple white glyph), Apache-2.0. They replaced earlier icons exported from Adobe Illustrator whose source was never recorded. `scripts/licenses/allergen-icons.test.mjs` keeps them free of editor exports and embedded rasters. |
| `docs/assets/screenshots/*`, `site/assets/screenshots/*` | Screenshots of a local `--demo` install, captured by `tools/screenshots/capture.mjs`. |
| `frontend/tests/**-snapshots/*.png`, `backend/internal/**/testdata/*` | Generated by the test suites, or synthetic. |

Checked on 2026-10-10:

- Every image in `frontend/public/onboarding/`, `docs/assets/screenshots/`,
  `site/assets/screenshots/` and `frontend/public/marketing-examples/` was
  opened and read. The screenshots show only seeded demo data: the demo
  venues Parrilla Quebracho Azul and Trattoria Bella Vista, names and tables
  from the demo generators, 555 phone numbers and `+54 11 0000-` numbers
  from `backend/internal/demo`. No real customer data appears.
- The two marketing examples are food photographs generated with Google
  Gemini, as their C2PA `trainedAlgorithmicMedia` metadata records. Google's
  Terms of Service, which cover its generative AI services since 22 May
  2024, say "Google won't claim ownership over that content"
  (<https://policies.google.com/terms>). The Gemini API Additional Terms say
  the same (<https://ai.google.dev/gemini-api/terms>).

## To confirm: provenance unknown

No files are pending. When one is added, list it in a table with the files,
what is known about them and why it matters.

For each row, the maintainer confirms one of these:

- It is the maintainer's own work, or generated by the maintainer. Move the
  row to the project-made table.
- It is used under a named licence. Add the licence text and attribution.
- Neither. Replace the files before publishing.

## Remote images (not redistributed)

Seed data, tests and docs point to about 150 `images.unsplash.com` URLs,
for example in `backend/scripts/demo_seed.sql` and
`backend/perf/seed/showcase/hours_extras.go`. The images load at run time
from Unsplash under the Unsplash License and are not part of this
repository or its images.
