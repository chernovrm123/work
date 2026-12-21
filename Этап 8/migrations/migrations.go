// Package migrations встраивает SQL-файлы миграций прямо в исполняемый файл,
// поэтому серверу не нужно искать папку migrations на диске при запуске.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
