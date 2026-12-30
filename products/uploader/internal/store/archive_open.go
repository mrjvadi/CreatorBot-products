package store

import "github.com/mrjvadi/products/uploader/internal/code"

// archiveOpen is the SQL form of "this code may be shown to a stranger": a
// code of the shared archive is listed, searched and browsed only while the
// owner has the archive switched on. Every public listing query ends with it,
// so switching the archive off closes them all at once.
const archiveOpen = `(c.id not like 'archive\_%' or exists (
		select 1 from settings s where s.key = '` + code.SharedArchiveSetting + `' and s.value = '1'))`
