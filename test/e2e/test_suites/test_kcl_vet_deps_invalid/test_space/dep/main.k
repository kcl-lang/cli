schema Name:
    first: str
    last: str

    check:
        len(first) > 0, "first must not be empty"
