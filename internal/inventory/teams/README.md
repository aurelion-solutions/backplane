# teams

Teams people work in: those who take an incident together, whatever product
it came from. Every product sees the same ones. A team is not a unit of the
customer's organisation — that is [`org_units`](../org_units/).

A name is unique, its case aside. Members are people of
[`directory_users`](../directory_users/); deleting a team leaves them be.

| Request | What it does |
|---|---|
| `GET /teams` | Every team with its members, by name |
| `POST /teams` | Makes one: `name`, `members` (ids) |
| `GET /teams/{id}` | One team |
| `PUT /teams/{id}` | The whole team: `members` take the place of those it had |
| `DELETE /teams/{id}` | Removes it |

Emits `inventory.team.created`, `.updated`, `.deleted`.
