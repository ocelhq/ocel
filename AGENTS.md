## Rules

The code is the explanation; comments say only what the code cannot. Zero comments is the baseline. A comment is justified only as a marker of an intentional gap — TODO, FIXME, HACK, a known breakage — never as a description of the code beneath it.

Fails when:

A comment restates what the adjacent code does.
A comment narrates a step ("loop over stacks", "build the request") or a section ("--- helpers ---").
A comment explains code that should instead be renamed, split, or simplified until it needs no explanation.
A gap marker has no actionable content — a bare TODO with no what or why.
An exported symbol in packages/, sdk/, python/ or crates/ lacks a doc-comment, or its doc-comment describes internals rather than the contract a user consumes.

A Go test is named after the function or method it tests: `TestFunc`, `TestType_Method`, or `TestFunc_aspect` when one target's tests span files. Each case is a `t.Run` subtest whose name is a sentence saying what the case shows.

Fails when:

A top-level test's name describes a behaviour instead of naming what it tests.
Two top-level tests in a file test the same function or method.
