package store

// Глобальный словарь произношений + кэш речи (§7).
// Проектный словарь живёт в документе (Project.Dict).

const dictSchema = `
CREATE TABLE IF NOT EXISTS dict_entries (
	scope TEXT NOT NULL DEFAULT 'global',
	lang TEXT NOT NULL DEFAULT '',
	match TEXT NOT NULL,
	replace TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (scope, lang, match)
);
CREATE TABLE IF NOT EXISTS speech_cache (
	key TEXT PRIMARY KEY,
	path TEXT NOT NULL,
	created_at TEXT NOT NULL
);
`

// DictEntry — строка словаря.
type DictEntry struct {
	Lang    string `json:"lang"`
	Match   string `json:"match"`
	Replace string `json:"replace"`
}

// ListDict возвращает глобальный словарь.
func (s *Store) ListDict() ([]DictEntry, error) {
	rows, err := s.DB.Query(`SELECT lang, match, replace FROM dict_entries
		WHERE scope='global' ORDER BY lang, match`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DictEntry
	for rows.Next() {
		var e DictEntry
		if err := rows.Scan(&e.Lang, &e.Match, &e.Replace); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SetDict пишет/обновляет запись словаря.
func (s *Store) SetDict(lang, match, replace string) error {
	_, err := s.DB.Exec(`INSERT INTO dict_entries (scope, lang, match, replace)
		VALUES ('global',?,?,?) ON CONFLICT(scope, lang, match)
		DO UPDATE SET replace=excluded.replace`, lang, match, replace)
	return err
}

// DeleteDict удаляет запись.
func (s *Store) DeleteDict(lang, match string) error {
	_, err := s.DB.Exec(`DELETE FROM dict_entries WHERE scope='global' AND lang=? AND match=?`,
		lang, match)
	return err
}

// CacheGet ищет файл в кэше речи.
func (s *Store) CacheGet(key string) (string, bool) {
	var path string
	if err := s.DB.QueryRow(`SELECT path FROM speech_cache WHERE key=?`, key).Scan(&path); err != nil {
		return "", false
	}
	return path, true
}

// CachePut кладёт файл в кэш (держим 500 свежих).
func (s *Store) CachePut(key, path string) error {
	_, err := s.DB.Exec(`INSERT INTO speech_cache (key, path, created_at) VALUES (?,?,?)
		ON CONFLICT(key) DO UPDATE SET path=excluded.path, created_at=excluded.created_at`,
		key, path, nowStr())
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`DELETE FROM speech_cache WHERE key NOT IN
		(SELECT key FROM speech_cache ORDER BY created_at DESC LIMIT 500)`)
	return err
}
