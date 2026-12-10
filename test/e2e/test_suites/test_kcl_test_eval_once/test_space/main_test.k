# Both cases change the top-level counter in place. With --eval-once, the
# package is evaluated once, so the second case sees the counter that the
# first case changed and fails.
test_first_bump = lambda {
    assert bump(counter).n == 1, "n is {}".format(counter.n)
}

test_second_bump = lambda {
    assert bump(counter).n == 1, "n is {}".format(counter.n)
}
