// Puts back internal/web/dist/.gitkeep, which the build's emptied output
// directory loses: go:embed needs the directory to exist, so a Go build
// without the web app (no Node) still compiles and serves "not built".
import { writeFileSync } from 'node:fs';

writeFileSync(new URL('../../internal/web/dist/.gitkeep', import.meta.url), '');
