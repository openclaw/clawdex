package dm

import (
	"context"
	"strings"

	"github.com/openclaw/clawdex/internal/model"
)

type discrawlRow struct {
	ChannelID     string `json:"channel_id"`
	Name          string `json:"name"`
	CounterpartID string `json:"counterpart_id"`
}

func Discrawl(ctx context.Context, path string, minMessages int) ([]model.SourceContact, error) {
	if strings.TrimSpace(path) == "" {
		path = "~/.discrawl/discrawl.db"
	}
	rows, err := queryRows[discrawlRow](ctx, "discrawl", path, discrawlQuery, minMessages)
	if err != nil || rows == nil {
		return nil, err
	}
	out := make([]model.SourceContact, 0, len(rows))
	for _, row := range rows {
		name := strings.TrimSpace(row.Name)
		if name == "" || row.ChannelID == "" {
			continue
		}
		accounts := map[string][]string{"discord": {"channel:" + row.ChannelID}}
		if row.CounterpartID != "" {
			accounts["discord"] = append(accounts["discord"], "user:"+row.CounterpartID)
		}
		out = append(out, model.SourceContact{
			Source:     "discord",
			ExternalID: row.ChannelID,
			Name:       name,
			Tags:       []string{"discord", "dm"},
			Accounts:   accounts,
		})
	}
	return out, nil
}

const discrawlQuery = `
with dm as (
  select
    c.id as channel_id,
    c.name as name,
    count(m.id) as messages
  from channels c
  join messages m on m.channel_id = c.id
  where c.guild_id = '@me' and c.kind = 'dm'
  group by c.id, c.name
  having count(m.id) > %d
),
self as (
  select m.author_id
  from channels c
  join messages m on m.channel_id = c.id
  where c.guild_id = '@me' and c.kind = 'dm' and m.author_id is not null
  group by m.author_id
  order by count(distinct c.id) desc, count(m.id) desc
  limit 1
),
author_counts as (
  select c.id as channel_id, m.author_id, count(m.id) as messages
  from channels c
  join messages m on m.channel_id = c.id
  where c.guild_id = '@me' and c.kind = 'dm' and m.author_id is not null
  group by c.id, m.author_id
)
select
  dm.channel_id,
  dm.name,
  coalesce((
    select ac.author_id
    from author_counts ac, self
    where ac.channel_id = dm.channel_id and ac.author_id <> self.author_id
    order by ac.messages desc
    limit 1
  ), '') as counterpart_id
from dm
order by dm.messages desc, lower(dm.name);
`
