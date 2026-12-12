## Rules

The code is the explanation; comments say only what the code cannot. Zero comments is the baseline. A comment is justified only as a marker of an intentional gap — TODO, FIXME, HACK, a known breakage — never as a description of the code beneath it.

Fails when:

A comment restates what the adjacent code does.
A comment narrates a step ("loop over stacks", "build the request") or a section ("--- helpers ---").
A comment explains code that should instead be renamed, split, or simplified until it needs no explanation.
A gap marker has no actionable content — a bare TODO with no what or why.
An exported symbol in packages/, sdk/, python/ or crates/ lacks a doc-comment, or its doc-comment describes internals rather than the contract a user consumes.