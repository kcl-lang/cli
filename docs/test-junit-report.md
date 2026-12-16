# JUnit XML Test Reports

`kcl test --junitfile <file>` writes the test results to a file as a JUnit XML report, besides printing them. CI services such as GitLab and Jenkins, and several actions for GitHub, read these reports to show which test cases failed and why.

## Write a report

For a module in the directory `app` with these files:

```python
# main.k
replicas = 1

# main_test.k
test_replicas = lambda {
    assert replicas == 1
}

# sub/port.k
schema Port:
    number: int

    check:
        0 < number < 65536, "invalid port ${number}"

# sub/port_test.k
test_port = lambda {
    assert Port {number = 80}.number == 80
}

test_https_port = lambda {
    assert Port {number = 4430000}.number == 443
}
```

```shell
kcl test ./... --junitfile report.xml
```

prints the same results as without the flag and writes this report, where the text of the failure is shortened:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<testsuites tests="3" failures="1" errors="0" time="0.009">
  <testsuite name="app" tests="1" failures="0" errors="0" time="0.004">
    <testcase name="test_replicas" classname="app" time="0.004"></testcase>
  </testsuite>
  <testsuite name="app/sub" tests="2" failures="1" errors="0" time="0.005">
    <testcase name="test_port" classname="app/sub" time="0.002"></testcase>
    <testcase name="test_https_port" classname="app/sub" time="0.003">
      <failure message="Instance check failed; Check failed on the condition: invalid port 4430000" type="EvaluationError">EvaluationError&#xA; --&gt; /path/to/app/sub/port_test.k:6:12 ...</failure>
    </testcase>
  </testsuite>
</testsuites>
```

- There is a `testsuite` for each package that has test cases. It is named after the directory of the package, starting with the name of the current directory. The `classname` of a test case is the name of its package, so test cases with the same name in different packages are told apart.
- A `failure` has the messages of the error as its `message`, and the whole error as its text.
- What a test case prints, e.g. with `print`, is in its `system-out`.
- The times are in seconds.

The report is also written when a test case fails. When there are no test files, it has no test cases, so the report of an earlier run is not left behind.

A package that cannot be tested, e.g. because of a syntax error, stops the tests with or without the flag. The report then has the results of the packages that were tested before it, and an `error` for that package:

```xml
  <testsuite name="app/sub" tests="1" failures="0" errors="1" time="0.000">
    <testcase name="app/sub" classname="app/sub" time="0.000">
      <error message="expected int, got str(s)" type="TypeError">...</error>
    </testcase>
  </testsuite>
```

`--junitfile` works with the other flags of `kcl test`, such as `--run`, `--eval-once` and [`--coverprofile`](test-coverage.md).

## Show the results in CI

With GitLab CI/CD, declare the report as an [artifact](https://docs.gitlab.com/ci/testing/unit_test_reports/):

```yaml
test:
  script:
    - kcl test ./... --junitfile report.xml
  artifacts:
    when: always
    reports:
      junit: report.xml
```

With Jenkins, use the `junit` step:

```groovy
stage('Test') {
    steps {
        sh 'kcl test ./... --junitfile report.xml'
    }
    post {
        always {
            junit 'report.xml'
        }
    }
}
```

With GitHub Actions, use an action that reads JUnit reports, e.g. [action-junit-report](https://github.com/mikepenz/action-junit-report), in a job with the `checks: write` permission:

```yaml
- name: Test
  run: kcl test ./... --junitfile report.xml
- name: Show the test results
  if: ${{ !cancelled() }}
  uses: mikepenz/action-junit-report@v6
  with:
    report_paths: report.xml
```

`when: always`, `always` and `if: ${{ !cancelled() }}` read the report when a test case fails, too.
