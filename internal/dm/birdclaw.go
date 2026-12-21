package dm

import (
	"cmp"
	"context"
	"strings"

	"github.com/openclaw/clawdex/internal/model"
)

type birdclawRow struct {
	ConversationID string `json:"conversation_id"`
	ProfileID      string `json:"profile_id"`
	Handle         string `json:"handle"`
	DisplayName    string `json:"display_name"`
	Title          string `json:"title"`
}

func Birdclaw(ctx context.Context, path string, minMessages int) ([]model.SourceContact, error) {
	if strings.TrimSpace(path) == "" {
		path = "~/.birdclaw/birdclaw.sqlite"
	}
	rows, err := queryRows[birdclawRow](ctx, "birdclaw", path, birdclawQuery, minMessages)
	if err != nil || rows == nil {
		return nil, err
	}
	out := make([]model.SourceContact, 0, len(rows))
	for _, row := range rows {
		name := cmp.Or(strings.TrimSpace(row.DisplayName), strings.TrimSpace(row.Title), strings.TrimSpace(row.Handle))
		if name == "" || row.ConversationID == "" {
			continue
		}
		accounts := map[string][]string{"x": {"dm:" + row.ConversationID}}
		if row.Handle != "" {
			accounts["x"] = append(accounts["x"], "@"+strings.TrimPrefix(row.Handle, "@"))
		}
		if row.ProfileID != "" {
			accounts["x"] = append(accounts["x"], "user:"+row.ProfileID)
		}
		out = append(out, model.SourceContact{
			Source:     "x",
			ExternalID: row.ConversationID,
			Name:       name,
			Tags:       []string{"x", "dm"},
			Accounts:   accounts,
		})
	}
	return out, nil
}

const birdclawQuery = `
select
  c.id as conversation_id,
  c.participant_profile_id as profile_id,
  coalesce(p.handle, '') as handle,
  coalesce(p.display_name, '') as display_name,
  c.title as title,
  count(m.id) as messages
from dm_conversations c
join dm_messages m on m.conversation_id = c.id
left join profiles p on p.id = c.participant_profile_id
group by c.id, c.participant_profile_id, p.handle, p.display_name, c.title
having count(m.id) > %d
order by messages desc, lower(coalesce(nullif(p.display_name, ''), nullif(c.title, ''), p.handle));
`
