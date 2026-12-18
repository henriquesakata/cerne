# cerne ui

Front-end mínimo (Vite + React + TypeScript) servido pelo próprio binário do
cerne via `go:embed` (`ui/embed.go` embute `ui/dist/`).

## Rebuild

`ui/dist/` é **commitado** de propósito: assim `go build ./...` gera o binário
completo a partir de um clone limpo, sem toolchain Node. Quem o escreve é o
workflow `ui-dist-build.yml`, no `main`, depois de cada merge que muda `ui/`
(F-0652): o PR leva só `ui/src` e **não** commita o `dist/`. Para ver uma tela,
rode o build abaixo e descarte o `dist/` gerado:

```bash
cd ui
npm install
npm run build
```

## Dev server

Com `cerne ui` rodando (porta 7717), o dev server do Vite faz proxy de `/api`:

```bash
cd ui
npm run dev
```
