// Копирует собранный фронт в internal/web/dist для встраивания в Go-бинарник.
// Кроссплатформенно (без rm/cp), чтобы работало и на Windows.
import { cpSync, rmSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const webDir = dirname(dirname(fileURLToPath(import.meta.url)));
const src = join(webDir, 'dist');
const dst = join(webDir, '..', 'internal', 'web', 'dist');

rmSync(dst, { recursive: true, force: true });
cpSync(src, dst, { recursive: true });
console.log(`Фронт встроен: ${dst}`);
