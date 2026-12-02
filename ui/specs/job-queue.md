# Specification: Job Queue

## Overview

The job queue page (`/settings/queue`) answers a single operational question: **what is CDS running,
what is it not running yet, and why**. It shows **the jobs the user can see**: how many there are in
each status, then the jobs that are not terminated yet, oldest queued first, which an operator
narrows down to a region, a hatchery, a project, or anything else a job carries. How busy CDS is
with the jobs of every project, and where they wait, is told by the job activity page, see
[job-activity.md](./job-activity.md).

CDS holds two queues: the jobs one, served by the v2 API, and the legacy one, served by the v1 API.
They have neither the same API, the same job shape, the same statuses nor the same fields, so they
stay **two independent lists, each with its own search**, displayed side by side — legacy jobs on the
left, jobs on the right.

They are named the way the global search names its results: the plain name for the current thing, the
`-legacy` one for what it replaces, see [global-search.md](./global-search.md).

The search boxes are the shared filter input, so a queue search reads like a run search, see
[workflow-run-search.md](./workflow-run-search.md).

---

## 1 — What is Displayed

### 1.1 Layout

The page is read top to bottom, and scrolls under its breadcrumb, which stays in place. Under it
come the **two lists** of the jobs the user can see (§3), side by side, each under its live
breakdown, which ends with its counts per status (§1.7), and its search box. Neither the breakdown
nor a list changes height with what it holds, so that jobs coming and going never move anything on
the page: a list fills the height the window leaves it, a few rows at least, and scrolls past it.

Picking a value in the breakdown adds it to the search of its list, or takes it out when it is there.

### 1.2 Two Independent Queues

The page owns the URL and the layout. Each queue owns its request, its search, the filter keys it
offers, its live breakdown and the counts per status it holds, its client side behaviour and its
rendering: the legacy list can be deleted the day the v1 queue is, without touching the other one.

Each list is titled with the number of jobs it holds, so neither is ever silently empty.

### 1.3 Queue Statuses

A job is in the queue as long as it is not terminated. It goes through:

| Status | Meaning |
|---|---|
| `Blocked` | held by a gate or a concurrency rule, not schedulable yet |
| `Waiting` | schedulable, waiting for a hatchery to take it |
| `Scheduling` | taken by a hatchery, waiting for the worker it started |
| `Building` | running on a worker |
| `Retrying` | being retried |

A legacy job only ever is `Waiting` or `Building`.

### 1.4 Columns

Five columns, each of them answering one question, plus the button stopping the job. Each column is
given the width its content needs, and the list scrolls sideways rather than squeezing them: the two
queues share the window width, and a squeezed column is unreadable in both.

| Column | Answers |
|---|---|
| Since | since when is it there |
| Status | is it running |
| Project | whose is it |
| Job | what is it — the workflow run it belongs to, linking to the job in the run, then the name of the job and its identifier, which is copyable |
| Details | why is it not running, or where is it running — `key: value` items, related ones on the same line |

The `key: value` items are named after the filters they stand for, so that an item teaches the
search language; the ones that are filters carry the magnifier of the shared searchable component,
dimmer than the value it narrows on, the way the run list does, narrowing that queue to that value
while keeping the rest of its search and going back to its first page. Related items share a line,
which wraps rather than cutting them. Empty values are left out, and a line left empty too; the
lines and their items are **always given in the same order**, the requirements of a legacy job
sorted, so that two jobs can be compared line by line rather than read.

A worker model is named by its path, whose project and repository are already columns of their own,
so only its name is displayed; the path is what is searched on, and what the tooltip reads.

A job carries, a line each:

1. what it runs on: its worker model, model type and os/arch;
2. the size it asks for: its flavor and memory;
3. where it runs, in the order it gets there: its region, the hatchery that took it, the worker
   running it;
4. where it comes from: who triggered it, and the concurrency rule holding it.

A legacy job carries its worker model; the hatchery, the worker and who booked it; who triggered it;
then **every requirement it asks for** — the services it needs, the binaries it needs — which is
what tells why it is not starting.

A row does not unfold: a list is read, not explored. What is not on it is in the job itself, one
click away.

### 1.5 Live Breakdown: Where the Jobs Pile Up

Above each list, a **Live breakdown** — **Legacy live breakdown** above the legacy one — breaks the
queue down into short bar charts: **per project**, **per hatchery** and **per region**, biggest
share first, the hatchery one counting the jobs a hatchery took whatever their status, then **per
status** (§1.7). A job nobody took yet is counted in no hatchery. The legacy jobs have no region, so
the legacy breakdown has no region column. It comes before the search box, as it is what tells
where to search.

Every value is listed, two per line, read left to right, and **each column scrolls** past a few
lines, at a fixed height: a queue can hold hundreds of projects, and neither a block growing with
them nor a truncated list hiding them answers anything. The regions and the statuses, a handful
each, take narrow columns on the right, one per line. A column with more entries below fades at its
bottom edge, with an arrow pointing down, and at its top edge once scrolled.

The bars compare magnitudes inside one dimension and are all drawn in the same neutral colour, and
every count is written next to its bar. Only a status carries a hue, the one of its tag in the list,
next to its name.

The breakdown describes the **whole queue** the user can see: **no search narrows it**, not even the
one in the box under it. It is what tells where to look, so it must not already be looking there. As
that is not obvious from the figures, an info icon on its title and on each column says what is
counted: over which queue, and whatever which status or project.

A value of the breakdown is acted upon by clicking it, which **toggles** it in the search of its
list: the value is added to the ones already searched for its key, which are OR-ed, or taken out
when it is already there; the rest of the search is kept. A click narrows the list to a project,
another one adds a second project, and clicking either again takes it out. The detail lines of a
job, by contrast, replace the values of their key, as they narrow to that job's value.

The jobs queue counts server side, over the whole queue and not the page being displayed; the legacy
one counts in the browser, over the queue it already holds.

### 1.6 Timings, on the Status

A queue is read on the statuses, so the status is what carries the timings. Hovering it opens a card,
the way the workflow run timeline does, splitting the time of the job between the states it went
through — `waiting`, `scheduling` then `building` for a job, `waiting` then `building` for a legacy
one — each of them named next to the colour it is drawn in, with its duration and its share, then the
dates the job went through. A state not left yet is counted up to now, so a job waiting for a worker
is seen growing.

Nothing of that is drawn in the list itself: a bar on every line is noise until it is looked at. **The
card is also where the dates are read**: a row says how long ago a job was queued, not when — a list
has no room for a timestamp.

The point is to tell, on a `Building` job, how long it took to get started, without opening it.

### 1.7 Counts per Status

The last column of the breakdown of each list (§1.5) gives how many of the jobs the user can see
are in each status, in the order a job goes through them: `Blocked`, `Waiting`, `Scheduling`,
`Building` for the jobs, then `Retrying` when some are, and `Waiting`, `Building` for the legacy
jobs. A status with no job is listed with a zero, so that the column always reads the same. Each
status is named, next to the colour of its tag, so that the column and the list read alike.

Like the rest of the breakdown, the figures cover the **whole queue** the user can see, and **no
search narrows them**.

Each count toggles its status in the search of its list, as any value of the breakdown does (§1.5).
A value the list is narrowed to, a status or any other, is marked as such by its name in bold, which
leaves the row as it is, and said so to screen readers.

---

## 2 — Search

### 2.1 One Search per Queue

Each queue has its own search box, offering only the keys and the values that mean something for it:
a job has a model type and can be `Scheduling`, a legacy job has requirements and can not. A single
box would have to offer both vocabularies and silently ignore half of them.

### 2.2 Job Filters

The filters answer the question the page is for: **how much of the queue is waiting on what**.

| Key | Restricts to |
|---|---|
| `status` | queue statuses |
| `project` | project keys |
| `region` | regions |
| `modelType` | worker model types |
| `osArch` | worker model os/arch |
| `model` | the worker model the job asks for |
| `hatchery` | hatcheries that took a job |
| `initiator` | CDS or VCS user that triggered the run |

A queue is not searched the way runs are: what identifies one single job — a workflow, a job of it, a
worker — is not a filter, since narrowing to it leaves one line. Those are reachable through the free
text, which is what a one-off lookup is for.

Several values for the same key are OR-ed, different keys are AND-ed. The filters are applied by the
API, so they narrow the whole queue and not the page being looked at.

The values offered are those found in the whole queue the user can see; they are **not** narrowed by
the filters already in effect, so a filter can always be replaced by another one. Two of them are not
looked for in the queue but given by the model they belong to: `status` and `modelType` are
enumerations, so an operator is offered every value CDS knows, including those no job uses right now.

### 2.3 Legacy Job Filters

The legacy queue is searched on `status`, `project`, `hatchery`, `model` and `triggeredBy`, plus
**one key per requirement type** found in the queue, so `binary:git`, `service:postgres` or
`region:my-region` are filters as soon as a job asks for one. This is what tells why a legacy job is not
starting, or is slow to: the requirements are the reason.

The values offered are those of the whole legacy queue.

### 2.4 Free Text

A free text word matches, case-insensitively and anywhere inside the value, the identifiers and
fields of the queue being searched: for a job its ids, workflow path and run number, status, region,
model type, os/arch and worker model, hatchery, worker, initiator, concurrency rule name and matrix
values; for a legacy job its parameters and its requirements.

All words must match, so they can be given in any order and each one narrows the search further. The
`%`, `_` and `\` characters are matched literally.

**Not searched: the job definition.** A job definition is stored as a yaml document in a text column,
so searching it would mean a LIKE over a multi kilobyte blob for every row of the queue. The worker
model a job asks for is the one thing worth filtering on in there, so it is **denormalized into a
column of its own** when the job reaches the queue; the flavor and the memory next to it are
displayed but neither filtered nor searched.

### 2.5 Default Search

A queue opened without a search does not show everything: the jobs one opens on
`status:Waiting status:Scheduling` and the legacy one on `status:Waiting`, the jobs that are not
running yet, which is what a queue is looked at for. A default is **written in its search box**, so
that what is filtered is always what is displayed.

It is a default, not a floor: emptying a search box and submitting it searches every status of that
queue, and stays empty. Only opening the page without a search brings the default back.

### 2.6 URL

Both searches live in the same URL, named the way the two queues are: the job filters under their own
names — `status`, `modelType`, `hatchery`, the free text under `query`, the page under `page` — and
the legacy ones under the same names prefixed with `legacy-`, so `legacy-status`, `legacy-query`. A
queue view is therefore shareable and survives a reload, and the day the legacy queue goes away its
params go with it, leaving the others untouched.

A search runs when submitted with the Enter key, changed or not, and when the URL changes. The
button of each queue runs the search typed in its box, or the current one again when it is
unchanged.

---

## 3 — Authorization

The queue never widens what a user can see:

- an **administrator or maintainer** sees every job;
- any other user sees the jobs of the projects they can read, in the regions they can execute on.

A user allowed on nothing gets an empty queue rather than an error. The same scope bounds the values
the filters offer and the counts of the breakdown, so none of them leaks a project or a region name.

---

## 4 — Pagination

The jobs queue is searched and paginated by the API, which returns the total number of matching jobs
next to the page.

The v1 API returns its whole queue at once, so the legacy list has **no pager at all**: it holds
everything its search leaves and is scrolled through. Its search and its filter values are computed
in the browser, and searching it again costs no request as long as the queue is already loaded.

---

## 5 — Live Updates

Each list follows the job events pushed over the websocket. A job that enters its search is inserted
at its place in the queue, a job that leaves it is dropped, and the number of queued jobs is
refreshed shortly after. The events carry the whole job, so they are matched against the search the
way its API does, free text included.

Only the first page of the jobs queue is kept up to date this way: on any other page the events would
fight with the offset, so the following pages are refreshed on demand.

---

## 6 — Stopping a Job

A job can be stopped from its row. A legacy row stops the whole node run it belongs to, a job row
stops the job alone. The button waits for the API, and the job leaves the queue through the event
that follows.
