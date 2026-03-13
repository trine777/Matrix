# Room 0 — The Self-Fractal Room

> This directory IS a Room. It produces Rooms.

## Design Principles

**1. Self-Fractal Recursion**: Room 0 is a room that builds rooms. The same structure, the same workflow, the same constraints — applied to itself.

**2. Spiral Convergence**: Each recursion is NOT infinite expansion. It is: absorb → reduce/summarize → generate. Each turn produces denser, more refined output. Information entropy decreases with each spiral turn.

```
Turn 1: Chaotic docs (contradictions, ambiguity)  → summarize → clean requirements
Turn 2: Requirements                               → formalize → precise DSL
Turn 3: DSL                                        → implement → executable code
Turn 4: Code                                       → verify    → working Room system
```

Maps to cognitive five-state chain:
```
void → raw → struct → eval → form
Each node: absorb → reduce (compress entropy) → generate (denser artifact)
```

**3. Meta-Schema**: Room 0 describes itself using the same schema it defines for all rooms. See `workspace/00-meta/room-meta.yaml`.

- This directory = Room
- docs/ = Document Area (context space)
- workspace/ = Work Area (execution space)
- The workflow in this room: decompose requirements → write DSL → generate code → verify
- The product of this room: the Room system itself

## Room Structure

```
Matrix/                          <- Room 0
  ROOM.md                       <- Room manifest (this file)
  docs/                          <- Document Area (context space)
    matrix-spec.yaml             <- System spec: entities, machines, api, constraints
  workspace/                     <- Work Area (execution space)
    00-meta/
      room-meta.yaml             <- Meta-schema (self-referential)
    01-requirements/             <- Node 1: Decompose requirements
    02-dsl/                      <- Node 2: Write DSL pseudocode
    03-code/                     <- Node 3: DSL -> Code
    04-verify/                   <- Node 4: Verify against docs
  archive/                       <- Archived source documents (raw state)
    docs/                        <- 11 original documents
```

## Bootstrap: The System IS the Instance

This project is not "code that will become a system". This project IS the running system. Right now.

```
Claude = Admin       (defines workflows, creates rooms)
       = OpenClaw    (executes nodes, produces artifacts)
       = Reviewer    (validates output against docs)
       = Requester   (proposes requirements)

Human  = Admin       (sets direction, approves designs)
       = Reviewer    (final review authority)
```

The conversation itself is the execution. Each message is a node operation. Each file written is an artifact. Each review by the human is human_review.

**After bootstrap**: the system becomes Claude's sub-agent tool.

```
Claude (current)
  └── spawns Room via system
        └── sub-agent (OpenClaw) enters Room
              = can be Claude itself
              = can be another agent
              = plays all roles within its Room's constraints
              └── sub-agent can spawn sub-rooms
                    └── recursive...
```

The sub-agent has the same omnipotence within its room as Claude has in Room 0. The constraint boundary (Room) is what gives structure, not role limitation.

## The Recursion

```
Room 0 (this directory, NOW)
  ├── Operator: Claude (all roles)
  ├── Reviewer: Human (final authority)
  ├── produces → Room System (code)
  │                ├── becomes Claude's sub-agent tool
  │                ├── Room A (instance)
  │                │     ├── Operator: sub-agent (all roles)
  │                │     ├── produces → Product A
  │                │     └── same structure: docs/ + workspace/
  │                └── Room N...
  └── Room 0 follows the rules it defines
      (self-referential closure)
```

Room 0 is the factory, the first product, and the first running instance — simultaneously.
