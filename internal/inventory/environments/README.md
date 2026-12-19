# environments

Environments the customer runs — «Prod», «Test 2» — and the systems that
stand in each. Every product sees the same ones. A system may stand in
several environments and is the same system in each.

What a product knows of a system in an environment — its baselines, its
resources, its version, its address — that product keeps itself, by the ids
given here. Names change; ids do not. Because products hold on to the ids,
nothing here can be removed.

A name is unique, its case aside: environments among environments, systems
among systems.

| Request | What it does |
|---|---|
| `GET /environments` | Every environment with its systems, by name |
| `POST /environments` | Makes one: `name` |
| `GET /environments/{id}` | One environment |
| `PATCH /environments/{id}` | Gives it another `name` |
| `POST /environments/{id}/systems` | Stands a system in it: the one that has the `name`, or a new one |
| `PATCH /systems/{id}` | Gives the system another `name`, in every environment |

Emits `inventory.environment.created`, `.renamed`, `.system_added` and
`inventory.system.renamed`.
