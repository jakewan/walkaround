# Comment Conventions

In any file that carries comments, source and configuration alike:

- Explain **why**, the rationale or the constraint, not **what** the code already says.
- **Name the identifier, not its value.** "capped at `maxSize`" survives a change; "capped at 1 MiB" does not.
- **Name a set, not how many it holds,** unless the count carries the meaning.
- **State a claim about another system with its source, and with what happens if it is wrong.** It cannot be checked by reading this repository, and it goes stale when that system changes.
- **Never make an issue or pull request reference load-bearing.** State the constraint; a reader should not need GitHub to learn what the code must do.

Pointing at another file for fuller treatment is fine where the comment stands on its own without it.
