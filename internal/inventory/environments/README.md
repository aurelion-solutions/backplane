# environments

Environments the customer runs — «Prod», «Test 2» — the systems that stand
in each, and the modules of each system. Every product sees the same ones.
A system may stand in several environments and is the same system in each.

Three levels: a **system** (DBSS) is made of **modules** (Optima, TC), the
same modules in every environment; what stands in an environment is an
**instance** of a module — an application with `environment_id` and
`module_id` (see [applications](../../integrations/applications/)). An
environment may have several instances of one module, blue and green. A
monolith is a system of one module.

What a product knows of a system in an environment — its baselines, its
resources, its version, its address — that product keeps itself, by the ids
given here. Names change; ids do not. A system is taken out of an
environment only once no instance of its modules is there; it stays in the others,
and a product drops what it kept of it there when it no longer reads it.

A name is unique, its case aside: environments among environments, systems
among systems, modules among the modules of their system.

| Request | What it does |
|---|---|
| `GET /environments` | Every environment with its systems, each with its `modules`, by name |
| `POST /environments` | Makes one: `name` |
| `GET /environments/{id}` | One environment |
| `PATCH /environments/{id}` | Gives it another `name` |
| `POST /environments/{id}/systems` | Stands a system in it: the one that has the `name`, or a new one |
| `DELETE /environments/{id}/systems/{systemID}` | Takes the system out of it; 409 while an instance of its modules is there |
| `PATCH /systems/{id}` | Gives the system another `name`, in every environment |
| `POST /systems/{id}/modules` | Makes a module of the system: `name` |
| `PATCH /modules/{id}` | Gives the module another `name`, in every environment |
| `DELETE /modules/{id}` | Removes the module; 409 while an instance of it stands anywhere |

Emits `inventory.environment.created`, `.renamed`, `.system_added`,
`.system_removed`, `inventory.system.renamed` and `inventory.module.added`,
`.renamed`, `.removed`.
