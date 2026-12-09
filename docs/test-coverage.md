# Test Coverage

`kcl test --coverage` records the lines of the tested packages that the test cases run, and prints the line coverage after the test results. `kcl test --coverprofile <file>` also writes the coverage to a file in the LCOV format, which coverage services such as Codecov and Coveralls read.

## Print the coverage

For a package with these files:

```python
# lib.k
grade = lambda score: int -> str {
    result = "C"
    if score >= 90:
        result = "A"
    elif score >= 50:
        result = "B"
    result
}

# lib_test.k
test_grade_a = lambda {
    assert grade(95) == "A"
}

test_grade_c = lambda {
    assert grade(10) == "C"
}
```

```shell
$ kcl test --coverage
test_grade_a: PASS (23ms)
test_grade_c: PASS (2ms)
--------------------------------------------------------------------------------
PASS: 2/2
Coverage: 90.9% (10/11) lines
  /path/to/pkg/lib.k: 6/7 (85.7%)
  /path/to/pkg/lib_test.k: 4/4 (100.0%)
```

The summary gives the percentage of the executable lines that the test cases ran, and is followed by the covered and executable lines of each file. A line is executable when a statement starts on it, and covered when a test case ran that statement at least once, even if the test case failed. Here line 6 of `lib.k`, `result = "B"`, is the only line that no test case runs.

The test tool calls the test cases from a main file, `_kcl_test_<pid>.k`, that it generates in each package and removes after the run. That file is not part of the package, so it is not counted.

## Write an LCOV tracefile

```shell
kcl test ./... --coverprofile coverage.lcov
```

`--coverprofile` implies `--coverage`. The tracefile has a record for each file, sorted by the path. A record gives the absolute path of the file (`SF:`), the number of times that each executable line ran (`DA:<line>,<count>`), and the number of executable (`LF:`) and covered (`LH:`) lines:

```text
TN:
SF:/path/to/pkg/lib.k
DA:1,2
DA:2,2
DA:3,2
DA:4,1
DA:5,1
DA:6,0
DA:7,2
LF:7
LH:6
end_of_record
TN:
SF:/path/to/pkg/lib_test.k
DA:1,2
DA:2,1
DA:5,2
DA:6,1
LF:4
LH:4
end_of_record
```

The tracefile is also written when a test case fails. When there are no test files, it is empty, so the tracefile of an earlier run is not left behind.

## Upload the coverage in CI

With GitHub Actions, upload the tracefile to Codecov:

```yaml
- name: Test
  run: kcl test ./... --coverprofile coverage.lcov
- name: Upload the coverage
  if: ${{ !cancelled() }}
  uses: codecov/codecov-action@v7
  with:
    files: coverage.lcov
    token: ${{ secrets.CODECOV_TOKEN }}
```

or to Coveralls:

```yaml
- name: Upload the coverage
  if: ${{ !cancelled() }}
  uses: coverallsapp/github-action@v2
  with:
    file: coverage.lcov
    format: lcov
```

`if: ${{ !cancelled() }}` uploads the coverage when a test case fails, too.
