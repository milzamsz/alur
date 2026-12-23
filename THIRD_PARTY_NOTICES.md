# Third-party notices

Alur is released under the [MIT License](LICENSE). It includes or builds on the work of others, listed here. Each keeps
its own licence.

## Source and assets copied into this repository

| What | Where | Licence |
|---|---|---|
| [Edra](https://github.com/Tsuzat/Edra), slash menu and toolbar, adapted | `web/src/lib/editor/edra/` | MIT, [LICENSE](web/src/lib/editor/edra/LICENSE) |
| [shadcn-svelte](https://github.com/huntabyte/shadcn-svelte) components, some adapted | `web/src/lib/components/ui/`, `web/src/lib/hooks/` | MIT, text below |
| [Geist](https://github.com/vercel/geist-font) Sans and Mono | `web/static/fonts/geist/` | SIL OFL 1.1, [OFL.txt](web/static/fonts/geist/OFL.txt) |
| [Sora](https://github.com/sora-xor/sora-font), latin subset | `web/static/fonts/sora/` | SIL OFL 1.1, [OFL.txt](web/static/fonts/sora/OFL.txt) |
| [goilerplate](https://goilerplate.com), the project template this repository started from | parts of `web/` | 0BSD |

The Google and GitHub marks on the sign-in page belong to their owners and are used only to name those services.

### shadcn-svelte

```text
MIT License

Copyright (c) 2023 Hunter Johnston <https://github.com/huntabyte>
Copyright (c) 2023 CokaKoala <https://github.com/adriangonz97>
Copyright (c) 2023 shadcn

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Dependencies

The exact versions are in `go.mod`, `web/pnpm-lock.yaml`, `collab/pnpm-lock.yaml` and `package-lock.json`.

- **Go modules in the server binary:** MIT, BSD, Apache-2.0 and MPL-2.0.
- **npm packages:** almost all MIT; the rest are Apache-2.0, ISC, BSD, 0BSD, BlueOak-1.0.0, Python-2.0, CC0-1.0 or MPL-2.0.

**MPL-2.0 components.** They are used unmodified. Their source is available at these addresses:

| Component | Used for | Source |
|---|---|---|
| River (`riverqueue/river` and its `riverdriver`, `riverpgxv5`, `rivershared`, `rivertype` modules) | job queue, linked into the server binary | <https://github.com/riverqueue/river> |
| Lightning CSS | building the web app only | <https://github.com/parcel-bundler/lightningcss> |
| axe-core | accessibility tests only | <https://github.com/dequelabs/axe-core> |

The server image carries the licence texts of its Go modules and npm packages, and this file, in `/licenses`. The
collaboration server image keeps the licence files of its packages in `node_modules`.
