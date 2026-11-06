package store

// Asset — строка библиотеки (§5).
type Asset struct {
	ID           string   `json:"id"`
	Path         string   `json:"path"`
	SHA256       string   `json:"sha256"`
	Kind         string   `json:"kind"` // video|audio|image
	Name         string   `json:"name"`
	SizeBytes    int64    `json:"sizeBytes"`
	Width        int      `json:"width"`
	Height       int      `json:"height"`
	FPSNum       int      `json:"fpsNum"`
	FPSDen       int      `json:"fpsDen"`
	DurTicks     int64    `json:"durTicks"`
	DurTimescale int32    `json:"durTimescale"`
	SampleRate   int      `json:"sampleRate"`
	Channels     int      `json:"channels"`
	HasVideo     bool     `json:"hasVideo"`
	HasAudio     bool     `json:"hasAudio"`
	ProxyPath    string   `json:"proxyPath,omitempty"`
	ThumbPath    string   `json:"thumbPath,omitempty"`
	WavePath     string   `json:"wavePath,omitempty"`
	Missing      bool     `json:"missing"`
	Source       string   `json:"source,omitempty"`
	Author       string   `json:"author,omitempty"`
	License      string   `json:"license,omitempty"`
	SourceDate   string   `json:"sourceDate,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	CreatedAt    string   `json:"createdAt"`
}

const assetCols = `id, path, sha256, kind, name, size_bytes, width, height,
	fps_num, fps_den, dur_ticks, dur_timescale, sample_rate, channels,
	has_video, has_audio, proxy_path, thumb_path, wave_path, missing,
	source, author, license, source_date, created_at`

func scanAsset(rows interface{ Scan(...any) error }) (*Asset, error) {
	a := &Asset{}
	var hv, ha, miss int
	err := rows.Scan(&a.ID, &a.Path, &a.SHA256, &a.Kind, &a.Name, &a.SizeBytes,
		&a.Width, &a.Height, &a.FPSNum, &a.FPSDen, &a.DurTicks, &a.DurTimescale,
		&a.SampleRate, &a.Channels, &hv, &ha, &a.ProxyPath, &a.ThumbPath,
		&a.WavePath, &miss, &a.Source, &a.Author, &a.License, &a.SourceDate, &a.CreatedAt)
	a.HasVideo, a.HasAudio, a.Missing = hv != 0, ha != 0, miss != 0
	return a, err
}

// SetAttribution записывает происхождение файла (§15).
func (s *Store) SetAttribution(id, source, author, license, date string) error {
	_, err := s.DB.Exec(`UPDATE library_assets SET source=?, author=?, license=?, source_date=?
		WHERE id=?`, source, author, license, date, id)
	return err
}

// UpsertAsset вставляет ассет или обновляет путь при совпадении хеша.
// Возвращает (id, existed): existed=true — дедупликация, уже был.
func (s *Store) UpsertAsset(a *Asset) (string, bool, error) {
	var id string
	err := s.DB.QueryRow(`SELECT id FROM library_assets WHERE sha256=?`, a.SHA256).Scan(&id)
	if err == nil {
		// Дедуп: обновить путь (файл могли переместить) и снять missing.
		_, err = s.DB.Exec(`UPDATE library_assets SET path=?, missing=0 WHERE id=?`, a.Path, id)
		return id, true, err
	}
	now := nowStr()
	_, err = s.DB.Exec(`INSERT INTO library_assets (id, path, sha256, kind, name, size_bytes,
		width, height, fps_num, fps_den, dur_ticks, dur_timescale, sample_rate, channels,
		has_video, has_audio, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.Path, a.SHA256, a.Kind, a.Name, a.SizeBytes, a.Width, a.Height,
		a.FPSNum, a.FPSDen, a.DurTicks, a.DurTimescale, a.SampleRate, a.Channels,
		boolInt(a.HasVideo), boolInt(a.HasAudio), now)
	if err != nil {
		return "", false, err
	}
	return a.ID, false, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// GetAsset возвращает ассет с тегами.
func (s *Store) GetAsset(id string) (*Asset, error) {
	a, err := scanAsset(s.DB.QueryRow(`SELECT `+assetCols+` FROM library_assets WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	a.Tags, _ = s.AssetTags(id)
	return a, nil
}

// AssetTags — теги ассета.
func (s *Store) AssetTags(id string) ([]string, error) {
	rows, err := s.DB.Query(`SELECT tag FROM asset_tags WHERE asset_id=? ORDER BY tag`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListAssets — поиск: q по имени/пути, tag, kind. Простой LIKE (до 10 тыс. — хватает).
func (s *Store) ListAssets(q, tag, kind string, limit, offset int) ([]*Asset, int, error) {
	where := "1=1"
	var args []any
	if q != "" {
		where += " AND (name LIKE ? OR path LIKE ?)"
		args = append(args, "%"+q+"%", "%"+q+"%")
	}
	if kind != "" {
		where += " AND kind=?"
		args = append(args, kind)
	}
	if tag != "" {
		where += " AND id IN (SELECT asset_id FROM asset_tags WHERE tag=?)"
		args = append(args, tag)
	}
	var total int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM library_assets WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.Query(`SELECT `+assetCols+` FROM library_assets WHERE `+where+
		` ORDER BY created_at DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	// Теги одним запросом.
	if len(out) > 0 {
		ids := make([]any, len(out))
		marks := ""
		for i, a := range out {
			ids[i] = a.ID
			if i > 0 {
				marks += ","
			}
			marks += "?"
		}
		trows, err := s.DB.Query(`SELECT asset_id, tag FROM asset_tags WHERE asset_id IN (`+marks+`)`, ids...)
		if err == nil {
			byID := map[string][]string{}
			for trows.Next() {
				var aid, tg string
				if err := trows.Scan(&aid, &tg); err == nil {
					byID[aid] = append(byID[aid], tg)
				}
			}
			trows.Close()
			for _, a := range out {
				a.Tags = byID[a.ID]
			}
		}
	}
	return out, total, nil
}

// SetAssetDerived записывает пути производных (прокси/миниатюра/волна).
func (s *Store) SetAssetDerived(id, proxy, thumb, wave string) error {
	_, err := s.DB.Exec(`UPDATE library_assets SET proxy_path=?, thumb_path=?, wave_path=? WHERE id=?`,
		proxy, thumb, wave, id)
	return err
}

// SetAssetMissing помечает отсутствие файла (relink).
func (s *Store) SetAssetMissing(id string, missing bool) error {
	_, err := s.DB.Exec(`UPDATE library_assets SET missing=? WHERE id=?`, boolInt(missing), id)
	return err
}

// RepointAsset меняет путь ассета (перепривязка).
func (s *Store) RepointAsset(id, path string) error {
	_, err := s.DB.Exec(`UPDATE library_assets SET path=?, missing=0 WHERE id=?`, path, id)
	return err
}

// AssetIDBySHA ищет запись по хешу содержимого ("" — нет такой).
func (s *Store) AssetIDBySHA(sha string) string {
	var id string
	_ = s.DB.QueryRow(`SELECT id FROM library_assets WHERE sha256=?`, sha).Scan(&id)
	return id
}

// ReplaceAssetFile подменяет файл записи на другой (перепривязка с заменой):
// технические поля — от нового файла, имя, теги и атрибуция остаются,
// производные (прокси, миниатюра, волна) сбрасываются до пересборки.
func (s *Store) ReplaceAssetFile(id string, a *Asset) error {
	_, err := s.DB.Exec(`UPDATE library_assets SET path=?, sha256=?, kind=?, size_bytes=?,
		width=?, height=?, fps_num=?, fps_den=?, dur_ticks=?, dur_timescale=?, sample_rate=?, channels=?,
		has_video=?, has_audio=?, proxy_path='', thumb_path='', wave_path='', missing=0 WHERE id=?`,
		a.Path, a.SHA256, a.Kind, a.SizeBytes, a.Width, a.Height, a.FPSNum, a.FPSDen,
		a.DurTicks, a.DurTimescale, a.SampleRate, a.Channels, boolInt(a.HasVideo), boolInt(a.HasAudio), id)
	return err
}

// RenameAsset меняет отображаемое имя.
func (s *Store) RenameAsset(id, name string) error {
	_, err := s.DB.Exec(`UPDATE library_assets SET name=? WHERE id=?`, name, id)
	return err
}

// DeleteAsset удаляет ассет (теги — каскадом).
func (s *Store) DeleteAsset(id string) error {
	_, err := s.DB.Exec(`DELETE FROM library_assets WHERE id=?`, id)
	return err
}

// SetTags заменяет теги ассета.
func (s *Store) SetTags(id string, tags []string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM asset_tags WHERE asset_id=?`, id); err != nil {
		return err
	}
	for _, t := range tags {
		if t == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO asset_tags (asset_id, tag) VALUES (?,?)`, id, t); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TagCount — тег и число ассетов.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// ListAllTags возвращает все теги с частотой.
func (s *Store) ListAllTags() ([]TagCount, error) {
	rows, err := s.DB.Query(`SELECT tag, COUNT(*) FROM asset_tags GROUP BY tag ORDER BY tag`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TagCount
	for rows.Next() {
		var tc TagCount
		if err := rows.Scan(&tc.Tag, &tc.Count); err != nil {
			return nil, err
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}
