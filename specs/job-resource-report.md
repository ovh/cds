# Specification: Job Resource Report

## Overview

A job asks for resources — a flavor, a memory size, a worker model — and a hatchery provisions a
worker for it. Nothing tells afterwards whether the job needed them: a job on a large flavor using a
fraction of it and a job running out of memory look the same from the outside.

The resource report answers that. Every job gets **one report**, built from what the worker measured
inside the job, what the hatchery provisioned and observed from the outside, and what the API derives
from both. Reports are then aggregated per project, workflow and job, and per hatchery, so that
questions like "does this job need this flavor" or "why does this hatchery not start more workers"
are answered from data.

The report covers jobs only; legacy jobs have none.

---

## 1 — The Report

### 1.1 One Report per Job

A job run has at most one report. It is created by the first report of the worker or of the hatchery,
updated while the job runs, and completed two minutes after the job ends, which leaves the hatchery the
time to report what it sees while cleaning up the worker. A report updated after being completed is
completed again. It is removed with the workflow run it belongs to, so its lifetime follows the run
retention.

A restart of a run copies the jobs it does not run again into its new attempt. A copy never ran: it has
no report of its own, and shows the report of the job that ran — the first one, however many restarts
copied it since — which every aggregation counts once.

A report holds no time series: it is a fixed set of values, overwritten by each update. Sending more
updates costs writes, never storage.

### 1.2 Sources

Each part of the report has one source, and a source only ever writes its own part.

| Source | Provides |
|---|---|
| Hatchery | the flavor requested and the flavor provisioned, the vCPU, memory and disk allocated, whether that size is the hatchery default because neither the job nor its worker model asked for one, the docker engine running the worker for a swarm hatchery, and the end reason seen from the outside (container or pod killed for memory, virtual machine in error) |
| Worker | the resource usage measured inside the job: CPU, memory, out of memory kills, resource pressure |
| API | the values derived from both once the job ends: ratios, core-hours, verdict |

The flavor provisioned can differ from the one requested: a hatchery translates the size asked into
a flavor of its provider, and falls back to its default flavor for a size it does not know. Only the
hatchery knows it, which is why the allocation comes from the hatchery and not from the job
definition.

### 1.3 Usage

The worker measures every second, locally, and keeps running aggregates; it never sends samples.

| Value | Meaning |
|---|---|
| CPU average | cores used on average over the job |
| CPU p95 | cores used at the 95th percentile of the samples |
| CPU max | highest one-second average |
| Memory peak | highest memory used |
| Out of memory kills | number of processes killed for memory during the job |
| Out of memory kills under an inner limit | on a virtual machine, the ones at a memory limit set inside it |
| CPU pressure | share of the job duration tasks spent waiting for CPU |
| Memory pressure | share of the job duration tasks spent stalled on memory |

The minimum is not kept: it is the idle time between steps and tells nothing.

On a virtual machine the worker is alone, so the whole machine is measured. In a container the
worker measures its own container, not the host. Memory is the memory the job cannot give back: the
file cache the kernel can reclaim is left out, otherwise a job reading many files would look short of
memory. CPU time and out of memory kills come from the counters the kernel keeps, so nothing happening
between two samples is lost; the memory peak is the highest of the samples.

On a virtual machine, a process can be killed at a memory limit set inside it, as in a container the
job started with a memory limit of its own: the machine did not run out of memory, so these kills
tell nothing of the flavor. Where the machine reports the limits reached by its cgroups (cgroup v2),
the kills they explain are counted apart, and only the others are the out of memory kills of the job.

A value the worker could not read is not a measure: it never counts as zero usage, and a failed read
never erases what an earlier one found. A worker that could read nothing at all sends no usage.

Usage is measured on Linux workers. On other systems the report only holds the hatchery part.

Service containers started next to a job are not measured; a service killed for memory is still
reported by the hatchery as an end reason.

### 1.4 When the Worker Reports

A report must survive the worker: a worker killed for memory cannot send anything after the fact, so
what led to it has to be sent before.

The worker reports:

- every 30 seconds while the job runs, the pace of its heartbeat;
- immediately when memory crosses 80 %, 90 % or 95 % of the memory limit it sees — the limit of its
  container, or the memory of its virtual machine;
- immediately when the memory peak grew by more than 10 % of that limit since the last report;
- immediately when an out of memory kill happens;
- once more when the job ends.

Immediate reports are rate limited to one every five seconds, so a job whose usage keeps moving
cannot flood the API.

Reporting never fails a job: a report the API refuses or does not answer within ten seconds is
retried with the next one, and a worker that cannot measure lets its job run unmeasured.

### 1.5 Derived Values and Verdict

When the report is completed, the API computes:

| Value | Meaning |
|---|---|
| Core-hours allocated | vCPU allocated × building time |
| Core-hours used | CPU average × building time, when the CPU could be measured |
| Memory-hours reserved | memory allocated × building time |
| Memory-hours never reached | (memory allocated − memory peak) × building time: what the job was given above its peak |
| CPU ratio | CPU p95 / vCPU allocated |
| Memory ratio | memory peak / memory allocated |
| Out of memory kills | the kills the worker saw, and one for a service the hatchery saw killed for memory; a worker the hatchery saw killed for memory counts once, as it may have reported the kill before dying |

The memory allocated is the one the hatchery reports, or the limit the worker saw when the hatchery
reported none. A CPU or a memory the worker could not measure gives no ratio, and a job whose CPU
limit could not be measured against is never found oversized.

Then a verdict, the first matching one:

| Verdict | When |
|---|---|
| `oom` | the hatchery reports the worker or a service was killed for memory, or the worker saw an out of memory kill |
| `unknown` | no usage could be measured |
| `undersized` | memory ratio ≥ 90 %, or memory pressure ≥ 10 % of the job duration; never for a job on the hatchery default size |
| `oversized` | CPU ratio ≤ 50 % and memory ratio ≤ 50 %: the job would fit in half the resources; never for a job on the hatchery default size |
| `fits` | otherwise |

The thresholds are API configuration; the values above are the defaults.

A completed report keeps the verdict it was given. When the rules or the thresholds change, an
administrator can compute again the derived values and the verdicts of the completed reports, of a
project or of all, from what they hold: the aggregations then read the new verdicts, while the
completed jobs already counted per verdict in the metrics (§3.3) stay counted as they were.

A job on the hatchery default size did not choose it, so it is told neither to shrink nor to grow;
running out of memory still gives `oom`. CPU pressure never makes a job undersized: a job using every
core it sees — a parallel build sized on the number of processors — stalls on CPU whatever its size,
and a container without CPU limit stalls on its neighbours on the host. Lacking CPU makes a job
slower, lacking memory makes it fail. The CPU pressure is still reported.

While the job runs, the same values are computed up to now each time the report is read, and the
verdict is shown as provisional.

When the allocation sets no CPU limit, as with containers started without one, the CPU ratio is not
computed, no core-hours are reserved, and the verdict relies on memory and pressure only: the memory
never reached is then what tells the waste. A swarm hatchery sets no CPU limit on its workers unless
its configuration gives one, which then counts as their vCPU. A Kubernetes worker without CPU limit
counts its CPU request as its vCPU.

---

## 2 — Hatchery Capacity

Each hatchery reports with its heartbeat:

- its limits: maximum workers, and where it has them maximum vCPU, memory and containers;
- its consumption against each limit;
- the limit that made it decline a job since its previous heartbeat, if any;
- what its consumption is made of, in groups.

Workers are always counted against the maximum workers of the hatchery configuration. A swarm
hatchery also limits the containers of each docker engine: a worker, the services started next to
it, and the containers stopped and not removed yet all count against it, so it can decline jobs with
fewer workers than its maximum. Its containers are reported apart from its workers, against the sum
of the maximums of its engines, a drained or paused engine counting for neither.

A worker takes time to appear once a job is taken: an image to pull, services to start first. The
workers a hatchery is starting count against its maximum until they appear, and a swarm hatchery
chooses the docker engine of a job by what the engine holds and what the starts in progress on it will
add, reserving there the worker and the services of the job. Starting many jobs at once can then
neither go past the maximum workers nor pile them on a single engine.

The groups depend on the provider, each with what it counts, the vCPU and memory it holds, and its
own maximum when it has one:

| Hatchery | Groups | Counts |
|---|---|---|
| Swarm | docker engine, against its maximum containers | workers, services, stopped containers |
| OpenStack | flavor | virtual machines running a worker, virtual machines in error |
| vSphere | flavor, or the size of the virtual machine when no configured flavor has it | virtual machines running a worker, virtual machines provisioned in advance |

A virtual machine powered off holds no vCPU nor memory.

The capacity is not stored: only the latest report of each hatchery is kept, and it is dropped when
the hatchery stops reporting for two minutes.

A consumption past its limit is reported as it is, and shown as over the limit: a hatchery holding more
than its limit is a finding, not a figure to cap.

The limit that made it decline a job is what answers "why not more": a hatchery running fewer
workers than its maximum is limited by something else, and it says what.

---

## 3 — Aggregations

The jobs of a run marked to delete are left out of the aggregations of the reports and of the hatchery
views: the run is on its way out, its jobs no longer describe the project. The counts of the queue
(§3.4) count every queued job, as the queue does.

### 3.1 Per Project, Workflow and Job

Finished reports are aggregated per project, workflow, job and flavor — the flavor provisioned, or
the one requested when the provider has none, as containers — over a period: number of runs,
core-hours reserved, used and never used, memory-hours reserved and never reached, memory ratio at
the 95th percentile, number of out of memory kills, and the share of each verdict. A run without a
CPU limit uses CPU against nothing reserved, so it leaves no core-hour unused; neither does a run
whose CPU could not be measured, as an unknown usage is not a waste — the same goes for memory. Each
also gives the size the job was given — vCPU and memory, the size it requested or the hatchery
default size — next to the most it used over the period — its highest CPU p95 and memory peak —, as
a job is sized on what it needs at worst; and how much of what was reserved came from runs on the
hatchery default size.

A job and flavor pair takes the verdict of its last run: a job fixed — given more memory, or less — is
told so by its next run, rather than once the runs before the fix leave the period. The verdicts of
all its runs are still counted.

A period holds every job CDS ran in it, which can be a great many. The totals of a period — runs,
core-hours, out of memory kills, verdicts — cover all of them, but the jobs themselves are only
listed when they have something to say: a job and flavor pair whose last run fits or could not be
measured is counted and left out of the list, unless asked for. The workflows and flavors of the
period are given all the same, listed or not.

The ranking across projects reads every report of the period: it is computed at most once every few
minutes, with the totals of the period, and does not give the memory ratio. It ranks every job,
whatever its verdict — a job on the hatchery default size can waste too — either on the core-hours
left unused or on the memory-hours never reached, up to a limit, and says how many job and flavor
pairs it left out. Whatever that choice, it also ranks the job and flavor pairs with the most out of
memory kills, with the verdict of their last run: a job killed for memory wastes little of it, so the
ranking of the waste does not show it.

The period cannot reach past the run retention: aggregations are computed from the reports, which
are removed with their runs.

### 3.2 Per Hatchery, Live

The reports of the running jobs of a hatchery, next to its capacity (§2), show what consumes it: each
job with its flavor requested and provisioned, its allocation, its current and peak usage.

### 3.3 History

The history is not kept in CDS. The API, which holds both the capacities and the reports, exports per
hatchery gauges — workers, containers, vCPU and their maximum, the limits reached, CPU and memory allocated to and
used by its running jobs — and counts the completed jobs per verdict. They are labelled with the
hatchery, its region and model type, never a project, workflow or job, which would both expose their
names to whoever reads the metrics and create one series per job.

### 3.4 Per Region and Model Type

The capacity of the hatcheries of a region is summed per worker model type — `docker`, `openstack`,
`vsphere` — never per hatchery: workers running and maximum, vCPU allocated and maximum, the limits
reached, the CPU efficiency of the running jobs, and the number of jobs waiting. Types are not merged
further, as two virtual machine providers do not share capacity. A type with jobs waiting and no
hatchery reporting its capacity says so, rather than reading as unlimited. These figures are shared
for a few seconds, as every open overview page reads them.

---

## 4 — Visibility

| Data | Visible to |
|---|---|
| The report of a job | users who can read the project, where the feature is enabled (§4.1) |
| The worker host of a job | users with the `manage-hatchery` global role, and maintainers |
| Aggregations per project, workflow and job | users who can read the project, where the feature is enabled (§4.1) |
| Rankings across projects | users with the `manage-hatchery` global role, and maintainers |
| Computing the verdicts again (§1.5) | administrators |
| A hatchery with its running jobs | users with the `manage-hatchery` global role, and maintainers |
| Capacity per region and model type, job activity page | administrators; the other users only when the API configuration opens it to them (`queueOverviewEnabled`, off by default), then for the regions they have the `list` or the `execute` role on: a user sees CDS where their jobs run |

Administrators see everything.

The capacity per region and model type is a set of figures: it names no hatchery, project, workflow
or job. Its figures cover the whole region, not only the jobs the user can see.

Knowing which hatchery took a job is not the same as knowing what a hatchery holds. A user sees the
hatchery of the jobs they can see, as the job and the queue already show it; the capacity, the
consumption and the running jobs of a hatchery, taken individually, are only shown to the users
allowed to see a hatchery with its running jobs.

### 4.1 Feature Flag

The report of a job and the resources page of a project are behind the `job-resource-report` feature:
maintainers and administrators always see them, the other users only where the feature is enabled,
its rule being given the `project_key`. Where it is not enabled, the job shows no resources, the page
is not offered — a link to it opens the project home instead — and their API answers forbidden. The
job activity page is not behind it. Workers and hatcheries report whatever the feature.

### 4.2 Who Writes

- A worker only reports on the job it runs.
- A hatchery only reports on the jobs it took.
- Derived values and verdicts are computed by the API only.

Usage is self-reported by the job's own worker: a job could misreport it. The report is meant to size
jobs, not to bill them.

---

## 5 — User Interface

### 5.1 Accessibility

A verdict or a limit reached is given as text with an icon, never by colour alone, with sufficient
contrast. Tables, filters and period selectors are reachable and usable from the keyboard, and
icon-only controls carry a label.

### 5.2 Worker Capacity

An administration page, **Worker capacity**, answers "the hatchery runs 50 workers, why not more". It
shows one card per hatchery, grouped per region, in an order that does not move from one refresh to
the next — regions, then hatcheries, by name — each region saying how many of its hatcheries decline
jobs. A card gives the limit that made it decline them, its consumption drawn against each of its
limits, what that consumption is made of — per docker engine, its workers, services and stopped
containers drawn against its maximum; per flavor, its virtual machines with the vCPU and memory they
hold, by name —, and how many jobs it runs, with how many are out of memory or undersized so far. On
demand, its running jobs: how they use what was allocated to them, their verdicts so far, how many run
per project, workflow and flavor — picking one narrows the list to it, as in the queue —, and the list
of them with project, workflow, job, flavor requested and provisioned, current and peak usage.

The lines are drawn against the limit, never against the data, so that a small hatchery never looks
full. The page is refreshed every 30 seconds.

### 5.3 Job

The job panel of a workflow run shows a **Resources** section in the job information: flavor
requested and provisioned with its allocation, CPU average, p95 and max, with the p95 drawn against
the vCPU allocated, the memory peak drawn against the memory allocated, out of memory kills — those
under an inner limit apart —, the end reason, and the verdict. A job on the hatchery default size is
marked as such. While the job runs, the section shows the usage so far, follows the updates, and
gives its verdict as provisional.

The worker host — the docker engine a swarm worker ran on — is only shown to the users allowed to
see it (§4).

The section is only shown where the report is visible (§4.1).

### 5.4 Project Resources

A **Resources** page of the project answers which jobs request resources they do not use, over a
period chosen by the user, and can be narrowed to a workflow — told apart from a workflow of the same
name in another repository — or to a flavor, picked among all those of the period, the jobs listed or
not. It reads from the summary to the detail:

- headline figures: the CPU and the memory used over the period, then what was reserved, told
  apart between what the jobs asked for and what the hatchery default size gave them, and what was
  never used or reached; runs and out of memory kills;
- of the jobs listed below, the ones wasting the most, of CPU or of memory as the user picks, each
  drawn as what it reserved split into what it used and what it never did;
- the share of runs per verdict;
- the jobs to look at, grouped by workflow, then job, then flavor. Each row sums every run of the job
  over the period, which it says, and gives first the size given next to the most used (§3.1),
  a job on the hatchery default size being marked as such, and the verdict of its last run (§3.1);
  the figures over time — core-hours and memory-hours reserved, used and never reached — come
  second, on demand, as they also measure how long a job runs: they come with the building time of
  the runs, which they are counted over, so that a core-hour reads as the vCPU reserved times that
  time, and each is drawn as what was used against what was reserved. How many job and flavor pairs
  are left out, their last run fitting or not measured, is said, and they can be listed too. The list keeps
  at most a thousand job and flavor pairs, those leaving the most CPU unused, and says how many it
  left out.

### 5.5 Job Activity

A **Job activity** page (see [job-activity.md](../ui/specs/job-activity.md)), next to the jobs queue,
tells for the regions the user can see how many jobs are in each state, whatever their project, and
where jobs wait — the capacity per region and model type of §3.4, the types with jobs waiting first.
A user whose job waits reads there whether CDS is busy and whether the type it asked for is full, and
on which limit.

### 5.6 Resource Usage

A second administration page, **Resource usage**, gives over a period the headline figures of all
projects, as the Resources page of a project does (§5.4), then, on CPU or on memory as the user picks,
the ten projects reserving the most, each drawn as what it reserved split into what it used and what
it never did, the ten jobs with the most out of memory kills, when there are any, and the jobs wasting
the most (§3.1). A job killed for memory gives its kills, on how many of its runs, the memory given
next to the most used and the verdict of its last run, so that one already fixed is told apart; the
share of all the kills the list holds is said, and its links open on memory. Each job says plainly which project, workflow, job
and flavor it is, with the size given next to the most used, and leads to the Resources page of its
project, narrowed to the workflow and listing all its jobs, on the same choice. A project leads to its
Resources page, on the same period and choice. The ranking stops at the hundred
jobs wasting the most, and says how many it left out. The period and the choice are kept in the
address of the page.
