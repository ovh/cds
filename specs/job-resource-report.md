# Specification: Job Resource Report

## Overview

A job asks for resources — a flavor, a memory size, a worker model — and a hatchery provisions a
worker for it, within the limits of its configuration and of its provider. When jobs wait, the
question is which of these limits holds them: "the hatchery runs 50 workers, why not more".

Each hatchery answers it by reporting its capacity, so that the question is answered from data.

---

## 1 — Hatchery Capacity

Each hatchery reports with its heartbeat:

- its limits: maximum workers, and where it has them maximum vCPU and memory;
- its consumption against each limit;
- the limit that made it decline a job since its previous heartbeat, if any.

The capacity is not stored: only the latest report of each hatchery is kept, and it is dropped when
the hatchery stops reporting for two minutes.

A consumption past its limit is reported as it is, and shown as over the limit: a hatchery holding more
than its limit is a finding, not a figure to cap.

The limit that made it decline a job is what answers "why not more": a hatchery running fewer
workers than its maximum is limited by something else, and it says what.

---

## 2 — History

The history is not kept in CDS. The API, which holds the capacities, exports per hatchery gauges —
workers, vCPU and their maximum, the limits reached. They are labelled with the hatchery, its region
and model type only.

---

## 3 — Visibility

The capacity and the consumption of a hatchery are only shown to users with the `manage-hatchery`
global role; administrators see everything.

Knowing which hatchery took a job is not the same as knowing what a hatchery holds: a user sees the
hatchery of the jobs they can see, as the job and the queue already show it, not its capacity.

---

## 4 — User Interface

### 4.1 Accessibility

A limit reached is given as text with an icon, never by colour alone, with sufficient contrast. The
page is usable from the keyboard, and icon-only controls carry a label.

### 4.2 Worker Capacity

An administration page gives the worker capacity of CDS and answers "the hatchery runs 50 workers,
why not more". It shows one card per hatchery, the ones that declined jobs first: the limit that made
it decline them, and its consumption drawn against each of its limits. The lines are drawn against
the limit, never against the data, so that a small hatchery never looks full. The page is refreshed
every 30 seconds.
