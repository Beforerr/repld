# `repld julia`

## Examples

```bash
# For a missing or stale manifest, resolve versions before Revise loads shared dependencies
julia --startup-file=no -e 'using Pkg; Pkg.instantiate()'
repld julia --project=test -e 'using ImportTestPackageOnce'
repld julia -E 'x = ImportTestPackageOnce.result()'
repld --fresh julia --project=@temp -e 'using Pkg; Pkg.add("Example")'
repld --session jl111 julia +1.11 -E 'VERSION'
repld --fresh julia -t 4 -E 'Threads.nthreads()'
```

## Revise

When `Revise` is available, repld loads it and revises before each eval, so saved edits apply on the next call. Dev'd packages pick up method and `const`/global changes; `includet`'d files only patch methods unless files/modules set `__revise_mode__ = :eval`.

Changes a live session can't apply (e.g. a failed Revise edit, changed `[extensions]`) make it stale: a file run restarts it, an eval warns on stderr. A failed edit is retried once its file is re-saved or the manifest changes (e.g. `Pkg.resolve()`), so fix the cause instead of restarting.

## Evals vs file runs

`-e`/`-E` evals run in `Main` like REPL input (soft scope, input transforms, `InteractiveUtils`); file runs `include` into a fresh module without them. In a file, assigning a global inside a top-level `for`/`while`/`try` needs `global x`.

## Traceback levels (`--trace`)

- `short`: exception message only.
- `smart`: default. Uses `CompactStackTraces.jl` when available on `LOAD_PATH`. The built-in fallback shows up to eight frames, keeping the throw site and skipping Base and Core calls.
- `full`: Julia's full traceback.

```bash
repld --trace full julia -e 'error("boom")'
repld trace --trace smart julia             # show last saved traceback, no rerun
```
