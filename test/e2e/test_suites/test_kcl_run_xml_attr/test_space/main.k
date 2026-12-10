schema TextView:
    @info(type="attr")
    "android:id": str
    @info(type="attr")
    "android:text": str
    hint: str

view = TextView {
    "android:id" = "@+id/name"
    "android:text" = "Name"
    hint = "Enter your name"
}
