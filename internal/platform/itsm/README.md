# itsm

An outside system that keeps incidents in place of the backplane. One is in
use at a time, named by the secret `itsm`; what is done with the incidents is
[`inventory/incidents`](../../inventory/incidents/)'s.

| Backend | What an incident is there | Put to | Settings |
|---|---|---|---|
| `jira` | A request of one request type in a service project; REST API version 2 | A person | `site_url`, `email`, `api_token`, `project`, `request_type` |
| `servicenow` | A row of `incident`; Table API | A group and a person | `instance_url`, `username`, `password`, `caller` (may be empty) |
| `bmc` | An entry of `HPD:Help Desk`; AR System REST API | A support group and a person | `server_url`, `username`, `password`, `customer_first_name`, `customer_last_name`, `support_company`, `support_organization`, `support_group`, `impact`, `urgency` |

Each is written against its vendor's documentation and tested against a
stand-in, not against a live system.

- A change answers the incident as the system has it after the change.
- A refusal, or no answer in 30 seconds, is a `*RefusedError` in the
  system's own words, without credentials.
- Jira says which moves there are from a status. ServiceNow and BMC do not:
  every stage but the one it is in is offered, and what their rules turn away
  comes back refused.

**A new backend**: one file with its `System`, a line in `factory.go`, its
settings in `Config` and in `core/config/itsm.go`.
