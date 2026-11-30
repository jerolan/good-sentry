package portal

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const catalogMaxHits = 1000

type catalogItem struct {
	ID       int64
	Created  time.Time
	Document json.RawMessage
}

type catalogCursor struct {
	Position *time.Time
	Offset   int
	Reverse  bool
	Keyset   catalogKeyset
}

type catalogKeyset struct {
	Created *time.Time
	ID      int64
}

func catalogQuery(query url.Values) (int, catalogCursor, bool) {
	limit := 50
	if query.Has("limit") {
		n, err := strconv.Atoi(query.Get("limit"))
		if err != nil {
			return limit, catalogCursor{}, false
		}
		if n != 0 {
			limit = max(0, min(n, 100))
		}
	}
	if !query.Has("cursor") {
		return limit, catalogCursor{}, true
	}
	decoded, err := base64.StdEncoding.DecodeString(query.Get("cursor"))
	if err != nil {
		return limit, catalogCursor{}, false
	}
	fields, err := url.ParseQuery(string(decoded))
	if err != nil {
		return limit, catalogCursor{}, false
	}
	var cursor catalogCursor
	if fields.Has("p") {
		value, _ := json.Marshal(fields.Get("p"))
		date, valid := parseReleaseAPIDate(value)
		if !valid {
			return limit, catalogCursor{}, false
		}
		cursor.Position = &date
	}
	if fields.Has("t") || fields.Has("i") {
		date, err := time.Parse(time.RFC3339Nano, fields.Get("t"))
		id, idErr := strconv.ParseInt(fields.Get("i"), 10, 64)
		if err != nil || idErr != nil || id <= 0 {
			return limit, catalogCursor{}, false
		}
		cursor.Keyset = catalogKeyset{Created: &date, ID: id}
	}
	if fields.Has("o") {
		offset, err := strconv.Atoi(fields.Get("o"))
		if err != nil {
			return limit, catalogCursor{}, false
		}
		cursor.Offset = max(0, min(offset, 100))
	}
	if fields.Has("r") {
		reverse, err := strconv.Atoi(fields.Get("r"))
		if err != nil {
			return limit, catalogCursor{}, false
		}
		cursor.Reverse = reverse != 0
	}
	return limit, cursor, true
}

func catalogLinks(page, remaining []catalogItem, current catalogCursor) (previous, next *catalogCursor) {
	var onward, back *catalogCursor
	if len(remaining) != 0 {
		onward = &catalogCursor{Reverse: current.Reverse}
		boundary := remaining[0].Created
		if len(page) == 0 {
			onward.Position = &boundary
		} else {
			last := page[len(page)-1]
			onward.Keyset = catalogKeyset{Created: &last.Created, ID: last.ID}
			// The reference reads the timestamp and offset and ignores the keyset.
			index := len(page) - 1
			for index >= 0 && page[index].Created.Equal(boundary) {
				index--
			}
			onward.Offset = len(page) - 1 - index
			if index >= 0 {
				onward.Position = &page[index].Created
			} else {
				onward.Position = current.Position
				onward.Offset += current.Offset
			}
		}
	}
	if current.Position != nil || current.Offset > 0 || current.Keyset.Created != nil {
		back = &catalogCursor{Reverse: !current.Reverse, Position: current.Position}
		if len(page) > 0 {
			first := page[0]
			back.Position = &first.Created
			back.Keyset = catalogKeyset{Created: &first.Created, ID: first.ID}
			if current.Offset > 0 {
				// Changing direction at a tied boundary starts just beyond the
				// displayed ties and skips the copies already on this page.
				index := 1
				for index < len(page) && page[index].Created.Equal(page[0].Created) {
					index++
				}
				back.Offset = index
				switch {
				case index < len(page):
					back.Position = &page[index].Created
				case len(remaining) > 0:
					back.Position = &remaining[0].Created
				default:
					back.Position = nil
				}
			}
		}
	}
	if current.Reverse {
		return onward, back
	}
	return back, onward
}

func catalogLink(publicURL url.URL, relation string, cursor *catalogCursor) string {
	if cursor == nil {
		return fmt.Sprintf(`<%s>; rel="%s"; results="false"`, publicURL.String(), relation)
	}
	fields := url.Values{}
	if cursor.Position != nil {
		fields.Set("p", cursor.Position.UTC().Format(time.RFC3339Nano))
	}
	if cursor.Reverse {
		fields.Set("r", "1")
	}
	if cursor.Offset > 0 {
		fields.Set("o", strconv.Itoa(cursor.Offset))
	}
	if cursor.Keyset.Created != nil {
		fields.Set("t", cursor.Keyset.Created.UTC().Format(time.RFC3339Nano))
		fields.Set("i", strconv.FormatInt(cursor.Keyset.ID, 10))
	}
	value := base64.StdEncoding.EncodeToString([]byte(fields.Encode()))
	query := publicURL.Query()
	query.Set("cursor", value)
	publicURL.RawQuery = query.Encode()
	return fmt.Sprintf(`<%s>; rel="%s"; results="true"; cursor="%s"`, publicURL.String(), relation, value)
}

func writeCatalogHeaders(w http.ResponseWriter, r *http.Request, publicURL url.URL, hits int, previous, next *catalogCursor) {
	publicURL.Path, publicURL.RawPath = r.URL.Path, r.URL.RawPath
	query := r.URL.Query()
	query.Del("cursor")
	publicURL.RawQuery = query.Encode()
	w.Header().Set("Link", catalogLink(publicURL, "previous", previous)+", "+catalogLink(publicURL, "next", next))
	w.Header().Set("X-Max-Hits", strconv.Itoa(catalogMaxHits))
	w.Header().Set("X-Hits", strconv.Itoa(hits))
}
