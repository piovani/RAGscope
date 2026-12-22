# Methodology

How the numbers in this project are produced, and how far they can be trusted.

## Corpus

The corpus is the LGPD (Lei nº 13.709/2018), the Brazilian data protection law.
It is public text, in Portuguese, and it is organized in articles, paragraphs and
items, which makes chunking a real question.

The text comes from the compiled version published by the Planalto portal.
That page shows revoked wording struck through. Copying it as plain text loses the
strike and mixes old and current versions: the same item of art. 5º appeared five
times. So the original page is kept in `data/sources/` and `ragscope convert`
rebuilds `data/raw/lgpd.txt` from it, dropping the struck-through parts. The
result has all 65 articles and one wording per item. See [data/README.md](../data/README.md).

## Golden set

`data/golden/questions.yaml` has 105 questions: 95 that the law answers and 10
that it does not (`unanswerable`). The system must refuse those.

### Evidence is text, not a chunk id

Each answerable question carries one or more **literal snippets of the law**. A
retrieved chunk counts as relevant if it contains a snippet (case and spacing are
ignored). Chunk ids change with every chunking strategy, snippets do not, so the
same golden set serves every experiment.

Consequences to keep in mind:

- When a question lists several snippets, **all** of them are required. There is no
  "any of these is fine".
- A snippet cut in half by a chunk border does not count. Snippets are kept short
  to make this unlikely, but it can happen.
- Every snippet must occur exactly once in the corpus. A repeated snippet would make
  unrelated chunks look relevant. `ragscope golden` checks that each snippet exists;
  uniqueness was checked with a script when the questions were written.
- A question can be answered by a passage that is not listed as evidence. That
  passage is counted as a miss.

### How it was written

The questions were drafted by an AI model from the law text, in three batches:

| Batch | Questions | Style |
|---|--:|---|
| 1 | 34 | close to the wording of the articles |
| 2 | 38 | everyday language ("Posso pedir uma cópia eletrônica de tudo que a empresa tem sobre mim?") |
| 3 | 33 | articles that still had no question |

Each of batches 2 and 3 was reviewed by a **separate, independent agent** that read
the law before reading the reference answer. It found problems in about a third of
the questions (13 of 38 and 12 of 33): answers stronger than the law ("Sim" where
the law says "poderá"), exceptions left out, evidence that did not cover the whole
answer, and one factual error. The fixes were checked against the law text before
being applied.

**This does not remove the bias of having a model write the questions.** A sample
reviewed by a person is still missing.

## Metrics

### Retrieval (`ragscope eval`)

No model is involved, so these are cheap and repeatable. They look at the first
`k` retrieved chunks of each answerable question.

| Metric | Meaning |
|---|---|
| Hit rate@k | share of questions with at least one relevant chunk in the top k |
| Recall@k | average share of a question's evidence snippets found in the top k |
| MRR | average of 1 / position of the first relevant chunk (0 if none) |

### Answers (`ragscope eval-answers`)

| Metric | Meaning |
|---|---|
| Correct refusal | share of unanswerable questions the model refused |
| False refusal | share of answerable questions the model refused, split by cause (below) |
| Citation rate | share of real answers that cite a passage like `[1]` |
| Correct | share of answerable questions answered like the reference answer, judged by a model (`--correctness`). A refusal counts as wrong. |
| Faithfulness | share of answers a judge model found supported by the passages (`--faithfulness`) |
| Cost | dollars spent, for hosted models only. Local models cost zero. |

Refusal is detected with a fixed marker word (`SEM_RESPOSTA`) that the prompt asks
the model to write, which is more reliable than reading a polite sentence.

**A refusal is split by cause.** For each answerable question the run records
whether all the evidence snippets were among the passages the model saw. If they
were not, refusing was the fair thing to do and the retriever is to blame. If they
were, the model refused with the answer in front of it. Counting both together
hides which part of the system to fix.

**Correct and faithful are different questions.** An answer can be fully supported
by a passage and still answer something else. This happened in the first sample,
when the model defined "pseudonimização" for a question about "anonimização". So
correctness is checked against the reference answer, with a short prompt that does
not need the passages, and faithfulness is checked against the passages, with a
longer prompt that is much slower.

### The judge is a model, so it is checked against a person

The judge is the same small model that writes the answers, because a bigger one
does not fit in memory. That is a weak judge, so its scores stay labeled "not
calibrated" until a person has graded a sample:

1. `ragscope grade-sheet` picks about 30 real answers to answerable questions,
   evenly spaced so the choice is not random, and writes a YAML file. Each entry
   has the question, the reference answer, the model's answer and the passages.
   **It does not show the judge's verdicts**, so the person is not anchored by them.
2. The person fills `human_correct` (required) and, if there is time,
   `human_supported`.
3. `ragscope calibrate` compares those grades with the judge's: percent agreement,
   Cohen's kappa (agreement beyond chance), the 2x2 table, the judge's false
   positives and false negatives, and the list of disagreements. With fewer than 20
   entries compared it warns that the sample is too small to trust.

Until step 2 is done, no judge number should be quoted as a result.

The sheet for the first full run is `data/golden/grade-sheet.yaml`. In that run the
judge called only 11.6% of the answers correct, which is suspiciously low for a model
that refused just 24% of the time, so the correctness number is the one most likely
to change after calibration.

## Query rewriting

Two rewrites change the question before the search. Both use the experiment's own
model, so a run is not mixed with a second one, and their calls are not counted in
the cost of the answers.

- **HyDE.** The model writes a short hypothetical passage, in the style of a law
  article, that would answer the question. The search uses the question plus that
  passage, which tends to be closer to the wording of the law than the question is.
  If the model fails or returns nothing, the run fails. It never falls back to the
  plain question, because that would hide the failure in the numbers.
- **Multi-query.** The model rephrases the question a few times, each version is
  searched and the rankings are merged with Reciprocal Rank Fusion. A chunk found by
  several versions beats one found by a single version.

## Hosted model

Two adapters reach hosted models: `openai` (the Chat Completions protocol, which
OpenAI, Azure OpenAI, GitHub Models, OpenRouter and most self-hosted servers speak,
selected with `base_url`) and `anthropic`. Both are tested against a fake server, but
**no run with a hosted model is part of the results**: it needs an API key and
money. The key is read only from an environment variable (`api_key_env`, or
`OPENAI_API_KEY` / `ANTHROPIC_API_KEY` by default), and the experiment must state
the prices per million tokens, so the cost can never be zero by accident. A server
on this machine (`localhost`, for LM Studio or vLLM) costs nothing per token and is
exempt, like Ollama. Even with a key and prices, a paid generator only runs with the
`--allow-paid` flag, so a stray key or a copied config cannot spend credits. The examples are in `configs/experiments/hosted/`, kept out of
the folder that CI validates.

## Regression gate

CI cannot run Ollama or a reranker, so it protects the parts that do not need them.
A test chunks the real corpus with both chunkers, searches it with BM25 and fails
if recall@5 or MRR drops below a threshold set a little under the measured value.
That guards the chunkers, the tokenizer, BM25, the metric code and the golden set
(every evidence snippet must still exist in the corpus). It does not measure
embeddings or model quality. The store integration test runs against a real
pgvector database in CI.

## Statistics

Comparing two experiments by their averages is not enough with this few questions.
`ragscope report` compares each experiment with the baseline **question by question**
and draws a 95% confidence interval for the mean difference with a paired bootstrap
(5000 resamples, fixed seed, so the same data always gives the same interval). A
difference is starred when its interval does not include zero.

Limits of this method:

- The bootstrap treats questions as independent, but several come from the same
  article. The real uncertainty is probably larger than the interval shows.
- An interval that includes zero does not prove there is no difference. It says
  that this many questions cannot tell.
- Every run saves a fingerprint of the golden set. `report` warns when it compares
  results that were scored on different versions of it.

## Retrieval quality round (reranker setups)

Written and committed before any of these variants was run. Each changes one
thing:

| Config | Change | Compared with |
|---|---|---|
| `quality-rerank-structural` (A) | structural chunks, reranker, no BM25 | `ablation-rerank`, `hybrid-rerank-structural` |
| `quality-hybrid-structural-bm25w05` (B) | BM25 weight 0.5 in RRF | `ablation-hybrid-structural` |
| `quality-hybrid-rerank-structural-bm25w05` (B2) | the same, with the reranker | `hybrid-rerank-structural` |
| `quality-rerank-structural-20` (C) | A with 20 candidates | A |
| `quality-rerank-structural-titles` (D) | A with chapter and section headings in each chunk | A |
| `quality-rerank-structural-300` (E) | A with long articles split at 300 words | A |

The weight 0.5 and the size of 300 words were picked once, not tuned.
Separately, as a diagnostic only, `ablation-rerank` and A are run with the
reranker reading up to 1024 tokens per pair (`RERANK_MAX_LENGTH=1024`).

**Decision rule.** The finalists are the two variants (A to E) with the highest
recall@1 on the 95 golden questions; ties go to recall@5, then MRR. They run,
together with `baseline`, `ablation-rerank` and `hybrid-rerank-structural`, on
`data/golden/heldout-model.yaml`: 55 questions written by a model, not reviewed
by a person, and used only for this. A finalist counts as better only if, against
`hybrid-rerank-structural`, the paired bootstrap 95% interval of recall@1 or
recall@5 on the held-out set is above zero and the golden set points the same way.
Anything else is inconclusive, and no default changes.

### Results

Δ is the paired bootstrap mean with its 95% interval. Golden set, 95 questions:

| Variant | recall@1 | recall@5 | Compared with | Δ recall@1 | Δ recall@5 |
|---|--:|--:|---|---|---|
| A structural + reranker | 0.737 | 0.911 | `ablation-rerank` | +0.060 [−0.046, +0.165] | +0.025 [−0.047, +0.098] |
| A | | | `hybrid-rerank-structural` | +0.042 [+0.000, +0.095] | +0.025 [−0.032, +0.081] |
| B BM25 0.5, no reranker | 0.547 | 0.823 | `ablation-hybrid-structural` | +0.000 [−0.058, +0.058] | +0.011 [+0.000, +0.032] |
| B2 BM25 0.5 + reranker | 0.705 | 0.900 | `hybrid-rerank-structural` | +0.011 [+0.000, +0.032] | +0.014 [+0.000, +0.039] |
| C 20 candidates | 0.737 | 0.949 | A | +0.000 [−0.032, +0.032] | +0.039 [+0.004, +0.084] |
| D headings | 0.784 | 0.916 | A | +0.047 [−0.011, +0.111] | +0.005 [−0.032, +0.042] |
| D | | | `hybrid-rerank-structural` | +0.089 [+0.021, +0.163] | +0.030 [−0.032, +0.089] |
| E 300 words | 0.739 | 0.896 | A | +0.002 [−0.037, +0.042] | −0.014 [−0.032, +0.000] |

D and E are the finalists by the rule. Held-out set, 55 questions:

| Config | recall@1 | recall@5 | Δ recall@1 vs `hybrid-rerank-structural` | Δ recall@5 |
|---|--:|--:|---|---|
| `baseline` | 0.364 | 0.745 | −0.273 [−0.436, −0.091] | −0.073 [−0.200, +0.055] |
| `ablation-rerank` | 0.636 | 0.873 | +0.000 [−0.145, +0.145] | +0.055 [−0.073, +0.182] |
| `hybrid-rerank-structural` | 0.636 | 0.818 | reference | reference |
| D headings | 0.727 | 0.909 | +0.091 [+0.000, +0.182] | +0.091 [+0.000, +0.182] |
| E 300 words | 0.691 | 0.909 | +0.055 [−0.036, +0.145] | +0.091 [+0.000, +0.182] |

- **No variant passes the rule, so no default changes.** D comes closest, but its
  interval starts at zero, not above it. Against `ablation-rerank`, D is +0.091
  [−0.073, +0.255] at recall@1. A was not a finalist, so the held-out set cannot
  tell the headings apart from simply dropping BM25.
- **Lowering the BM25 weight to 0.5 made almost no difference.** At that weight,
  with 20 results from each side, a chunk found only by BM25 can never beat one
  the vector search returned, so BM25 only reorders. This says nothing about
  weights above about 0.76, where it can still add chunks.
- **20 candidates** raised recall@5 on the golden set and not recall@1. It was not
  a finalist, so it has no held-out check.
- **Truncation probably matters for the fixed chunks.** Reading up to 1024 tokens instead
  of 512 moved `ablation-rerank` from 0.677 to 0.735 at recall@1 (+0.058 [+0.005,
  +0.116]) and from 0.886 to 0.939 at recall@5 (+0.053 [+0.000, +0.105]). On A,
  whose chunks mostly fit, there was no net change. This was a diagnostic: it has no
  held-out check, and its cost in latency and memory was not measured reliably.
- Equal k is not equal text: the five fixed chunks hold about 2,560 words, the
  five structural ones about 1,200, and about 980 in E.
- The held-out set is less independent than hoped: in 26 of its 55 questions the
  evidence equals, contains or is contained in a golden snippet (the questions
  differ). Looked at afterwards, on the other 29, D and E are both above
  `hybrid-rerank-structural`: recall@1 +0.138 [+0.034, +0.276] and recall@5
  +0.172 [+0.034, +0.310] for each. That split was not planned and does not change
  the verdict.
- Many comparisons were made, so an interval that barely excludes zero is weak
  evidence.

## Latency

Latency depends heavily on the machine. The saved runs were measured on an 8 GB
Mac with the swap almost full, where Docker, Ollama and the reranker compete for
memory, so read the absolute numbers as "this laptop, that day".

### Reranker precision

The local reranker server (`scripts/rerank_server.py`) now loads the model in
float16 on the Mac GPU. Measured on the same day with `ablation-rerank` (95
questions, 10 candidates each), with Postgres, Ollama and the server running:

| Precision | Mean | Median | p95 | recall@1 | recall@5 | MRR@5 |
|---|--:|--:|--:|--:|--:|--:|
| float32 (before) | 15.3 s | 12.7 s | 27.1 s | 0.677 | 0.886 | 0.795 |
| float16 (now) | 8.2 s | 7.1 s | 11.3 s | 0.677 | 0.886 | 0.795 |

The relevant passages came out at the same ranks for all 95 questions. float16
was faster on 86 of them. `hybrid-rerank-structural` in float16 also kept the
metrics of its saved float32 run (recall@1 0.695, recall@5 0.886).

Each full run was done once, float16 first. The conditions were noisy: load
average about 33 to 52 during float16 and 11 to 22 during float32, and swap in
use at the start 2.7 GB for float16 and 6.0 GB for float32. A shorter check with
the reranker alone, on 10 questions and alternating the two precisions, agrees:
means of 11.4 and 22.5 s in float32, 4.3 and 5.9 s in float16.

The gain most likely comes from memory. In that shorter check the GPU driver
held 2.3 GB instead of 3.3 GB, and the full float16 run wrote about 3.6 million
pages to swap against 13.4 million in float32. A machine with free memory should
gain less, but that was not tested. Set `RERANK_DTYPE=float32` to get the old
behaviour. This setting does not affect the TEI container used on x86.

## Reproducing the results

Run `make build` first. The commands below call `ragscope` as a shortcut for `./bin/ragscope`.

```bash
make up                          # Postgres with pgvector
make models                      # Ollama models: bge-m3 and llama3.2:3b
make corpus                      # optional: rebuild data/raw/lgpd.txt from data/sources

ragscope golden                  # every evidence snippet exists in the corpus
ragscope ingest -c configs/experiments/baseline.yaml              # fixed chunks
ragscope ingest -c configs/experiments/ablation-structural.yaml   # one chunk per article

for e in baseline ablation-bm25 ablation-hybrid ablation-structural ablation-hybrid-structural; do
  ragscope eval -c configs/experiments/$e.yaml
done

make rerank                      # in another terminal, for the reranker experiments
for e in ablation-rerank hybrid-rerank-structural; do
  ragscope eval -c configs/experiments/$e.yaml
done

ragscope report                  # each experiment's own k
ragscope report --k 1            # only the first result

# query rewriting (uses the model during retrieval)
for e in ablation-hyde ablation-multiquery; do
  ragscope eval -c configs/experiments/$e.yaml
done

# answers: refusals, citations and a correctness judge
ragscope eval-answers -c configs/experiments/baseline.yaml --correctness
# add --faithfulness to also judge support by the passages (slow), --limit N for a sample

# calibrate the judge with your own grades
ragscope grade-sheet --answers experiments/results/generation/<file>.json --out data/golden/grading/sheet.yaml
#   ...fill in human_correct in the sheet...
ragscope calibrate  --answers experiments/results/generation/<file>.json --sheet data/golden/grading/sheet.yaml
```

The first `make rerank` downloads the reranker model (about 2 GB).
