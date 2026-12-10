# Evaluate Each Package Once in Tests

By default, `kcl test` evaluates a package again for every test case: before each case runs, all the top-level statements of the package are evaluated, including the values that the case never reads. `kcl test --eval-once` evaluates each package once and runs all of its test cases in that evaluation.

## Speed up the tests

For a package with these files:

```python
# fixture.k
fixture = [{"i": i, "s": "item-${i}", "sq": [j * j for j in range(50)]} for i in range(20000)]

# fixture_test.k
test_case_1 = lambda {
    assert 1 + 1 == 2
}

test_case_2 = lambda {
    assert 1 + 1 == 2
}

test_case_3 = lambda {
    assert 1 + 1 == 2
}
```

each case evaluates `fixture` again:

```shell
$ kcl test
test_case_1: PASS (4322ms)
test_case_2: PASS (3811ms)
test_case_3: PASS (4244ms)
--------------------------------------------------------------------------------
PASS: 3/3
```

With `--eval-once`, `fixture` is evaluated once for the three cases, and `kcl test` takes about a third of the time:

```shell
$ kcl test --eval-once
test_case_1: PASS (3ms)
test_case_2: PASS (0ms)
test_case_3: PASS (0ms)
--------------------------------------------------------------------------------
PASS: 3/3
```

The duration of a case leaves out the evaluation of the package. The more cases a package has and the longer its evaluation takes, the more time `--eval-once` saves.

## What the test cases share

The test cases share the values of the package. A case that passes after changing one of them in place, e.g. an attribute of a schema instance that it got as a lambda argument, changes what the cases after it see:

```python
# main.k
schema Counter:
    n: int = 0

counter = Counter {}

bump = lambda c: Counter {
    c.n = c.n + 1
    c
}

# main_test.k
test_first_bump = lambda {
    assert bump(counter).n == 1, "n is {}".format(counter.n)
}

test_second_bump = lambda {
    assert bump(counter).n == 1, "n is {}".format(counter.n)
}
```

```shell
$ kcl test
test_first_bump: PASS (27ms)
test_second_bump: PASS (2ms)
--------------------------------------------------------------------------------
PASS: 2/2
$ kcl test --eval-once
test_first_bump: PASS (0ms)
test_second_bump: FAIL (6ms)
EvaluationError
 --> /path/to/pkg/main_test.k:6:1
  |
6 |     assert bump(counter).n == 1, "n is {}".format(counter.n)
  |  n is 2
  |


--------------------------------------------------------------------------------
PASS: 1/2
FAIL: 1/2
```

A case that fails hands the next case a freshly evaluated package, so the changes that it made are not seen by the cases after it.

Do not use `--eval-once` for a package whose test cases change its values in place and rely on getting a freshly evaluated package each. In the other packages, each case passes or fails as it does without it. See [kcl-lang/kcl#2256](https://github.com/kcl-lang/kcl/pull/2256) for all the differences.

## Use it with the other flags

`--eval-once` works with `--run`, `--fail-fast` and `--coverage`. The [line coverage](test-coverage.md) and the LCOV tracefile written by `--coverprofile` are the same with and without it.
