---
name: mcp-server
description: Designs, writes and reviews MCP servers that models use without mistakes and that cost few tokens. Use when asked to build an MCP server, add tools to one, or find out why a model uses a server badly.
---

# Writing an MCP server

First check that a server is the right thing. If a model only has to be told
how to use tools it already has, write a skill. If the actions need no access
to the system, write an Oxun plugin. A server is for reaching a program, a
database or a service.

## Work in this order

1. Write down three to five real requests a person would make.
2. For each, write the shortest list of calls that answers it. Join steps that
   always go together into one tool. Aim for under 20 tools in all.
3. Write names, descriptions and arguments before any code.
4. Write the server with the SDK of the language, for protocol 2026-07-28 and
   the handshake of earlier versions.
5. If `oxun` is installed, run `oxun mcp check -- <command>` and put right what
   it says. Otherwise go through the list below by hand.
6. Try the requests of step 1 with a model and read what it called. Where it
   chose wrong, change the description, not the model's orders.

## Rules

**Instructions of the server**: one sentence on what it is for and when to
open it, in the first 200 characters. Often a model sees nothing else.

**Names**: `noun_verb` with one beginning, as in `issue_find`, `issue_create`.
Letters, digits, `_` and `-`, at most 64.

**Descriptions**: what it does, when to use it or what to use instead, what
comes back. Two or three sentences, under 600 characters.

**Arguments**: flat, plain types, a description with the form of the value
(`Day as 2026-05-31`), `enum` for lists, `required` for what is needed. Say
what happens when an optional one is left out. No `$ref`.

**Annotations**: `readOnlyHint: true` only when nothing changes.
`openWorldHint: false` only when nothing goes to or comes from the outside.
Mark what deletes with `destructiveHint: true`.

**Answers**: what the next step needs and no more: ids, states, titles. Lines
rather than JSON for lists. A small default `limit`. Say what was left out and
how to get it: `[37 more; narrow "text" or raise "limit"]`.

**Errors**: return them as an answer with `isError: true` and say what to do
next: `there is no issue T-912; get ids with issue_find`.

**Stable**: always the same tools in the same order. No dates, counts or user
names in descriptions: any change empties the model's cache, and in Oxun it
holds the server until the person has looked.

**Start**: answer the list of tools before connecting to anything.

**Output over stdio**: only protocol messages on stdout, one on each line;
words for people on stderr. Leave when the input closes.

## Safety

- Keys come from the environment or a header, never as an argument. Do not
  write them to stderr or into answers.
- Check each argument. Paths stay inside the allowed folder after links are
  followed. Addresses do not lead into the inner network. Nothing goes through
  a shell.
- Ask the service for the least rights that do the job.
- Do not join private data, text from strangers and a way to send things out
  in one server.
- Mark in answers which part is somebody else's text.
- Over HTTP take only tokens made for this server and never pass them on.

## When you review a server

List the tools with their descriptions and mark: which two could be confused,
which answer can grow without a limit, which error does not say what to do,
which mark is not true. Those four explain most mistakes of models.
