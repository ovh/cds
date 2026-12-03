# Specification: Job Activity

## Overview

The job activity page (`/settings/job-activity`) answers the question a user whose job waits asks: **is
CDS busy, and where do jobs wait**. It tells it for every job of the regions the user can see,
whatever its project: the life of a job, from blocked to building, then the capacity of the regions
per model type, which says whether the type a job asked for is full, and on which limit.

It describes CDS, not the user's jobs: those are listed by the jobs queue, see
[job-queue.md](./job-queue.md). The figures come from the capacity per region and model type of
[job-resource-report.md](../../specs/job-resource-report.md) (§3.4).

---

## 1 — What is Displayed

### 1.1 Layout

The page is read top to bottom, and scrolls under its breadcrumb, which stays in place:

1. a line saying what the page covers — every job of the regions the user can see, whatever its
   project — next to the refresh button (§2);
2. **Life of a job**: how many jobs are in each state, in the order a job goes through them (§1.2);
3. **Where jobs wait**: the capacity of the regions per model type, one card each (§1.3).

### 1.2 Life of a Job

A band reads the queue as the life of a job. It gives one count per state — `Blocked`, `Waiting`,
`Scheduling`, `Building` — with an arrow from each state to the next. What a job in a state is doing
is told by an info icon beside its name rather than written out, opened on hover or keyboard focus:
held by a gate or a concurrency rule, waiting for a hatchery to take it, a hatchery starting its
worker, running on a worker. Jobs being retried are counted apart, after the row, zero included, so
that the band always holds the same parts.

Each state is named with the colour of its tag in the jobs queue, so that the band and the queue read
alike.

The figures count **every job in the queue of the regions the user can see, whatever its project**:
the state of CDS, not of the user's jobs, so that a user whose job waits reads how busy CDS is. The
states are not links: narrowing the list of the user's jobs from a count of everybody's would not
list what the count says. A figure not loaded yet is shown as a dash, never as zero.

The legacy jobs have no region, so they are not counted there; their counts are with the user's jobs
in the jobs queue.

### 1.3 Where Jobs Wait: Is the Type Full

Under the band, **Where jobs wait** gives the capacity of the hatcheries of each region the user can
see, summed per worker model type, one card per region and model type. It is what tells a user whose
job waits whether the type it asked for is full, and on which limit.

Each card is titled with its region and model type. It reads in two parts, so that the jobs and the
workers they wait for are never mixed up: first the demand — how many jobs of that region and model
type wait for a worker —, then, set apart under **Capacity**, the supply of all the hatcheries
serving it, summed:

| Part | Answers |
|---|---|
| Jobs waiting for a worker | the first line: jobs of that region and model type waiting for a worker |
| Hatcheries declining jobs | when a hatchery declined a job lately, an alert naming the limits that made it do so |
| Workers | workers running against the maximum, as a line drawn against the limit; `∞` and no line when one of the hatcheries has no worker limit |
| vCPU | vCPU allocated against the maximum, the same way, only when the hatchery knows them |
| CPU used | when jobs run: the share of the vCPU allocated to them that they use, as a line whose solid part is what is used |

The lines are drawn against the limit, never against the data, so that a small pool never looks full.
A limit reached and a limit exceeded each have an icon of their own next to the line, said in words to
screen readers. What the CPU used line measures is told by the info icon of the title.

A card can exist while no hatchery reports a capacity for its type, when jobs wait for a type no
hatchery serves right now. Its maximums then mean nothing: instead of the lines, it says **No
hatchery reporting**, next to an icon.

The cards with jobs waiting on a type declining jobs come first, then the ones with the most jobs
waiting. They come in a grid of fixed columns: two per line on the narrowest windows, then three,
four, and six at most on wide ones. The block takes the height its cards need; while it is read the
first time, it says so in a line.

The block names no hatchery, project nor job, and covers the whole region rather than the jobs the
user can see.

---

## 2 — Refresh

Both parts are read when the page opens, then every 30 seconds, and again with the refresh button.
An answer older than the one displayed is dropped, and a failure to read either of them is told
once, not on every reading, until a reading succeeds again.

---

## 3 — Authorization

The overview is shown to administrators, and to the other users only when the configuration of the
API opens it to them (`queueOverviewEnabled`), then for the regions they can list or run jobs on. A
user it is not open to is told so on the page, rather than by an error.

It counts the jobs of every project, but only per status and per region and model type, so that it
names no project, see [job-resource-report.md](../../specs/job-resource-report.md) (§4).

The menu entry leading to the page follows the same rule: it is offered to administrators, and to the
other users when the configuration of the API opens the overview.
