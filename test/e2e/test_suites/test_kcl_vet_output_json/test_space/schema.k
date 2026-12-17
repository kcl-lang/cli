schema User:
    name: str
    age: int

    check:
        age >= 18, "must be adult"
