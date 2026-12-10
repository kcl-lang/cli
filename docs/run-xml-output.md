# XML Output

`kcl run --format xml` writes the output of a KCL program as XML:

- The output is wrapped in a `<root>` element, and every top-level variable becomes a child element of it.
- The keys of a dict and the attributes of a schema instance become child elements, and a scalar value becomes the text of its element.
- Each item of a list becomes an `<item>` element.
- The documents of a YAML stream, e.g. written with `manifests.yaml_stream`, become `<root>` elements of a `<results>` element.

## Write XML attributes

XML formats such as Android layouts set values as attributes of an element instead of as child elements. Decorate a schema attribute with `@info(type="attr")` to write it as an XML attribute of the element of the schema instance:

```python
# layout.k
schema TextView:
    @info(type="attr")
    "android:id": str
    @info(type="attr")
    "android:text": str
    hint?: str

schema LinearLayout:
    @info(type="attr")
    "android:orientation": str = "vertical"
    views: [TextView]

layout = LinearLayout {
    views = [
        TextView {"android:id" = "@+id/name", "android:text" = "Name", hint = "Enter your name"}
        TextView {"android:id" = "@+id/mail", "android:text" = "Mail", hint = "Enter your mail"}
    ]
}
```

```shell
$ kcl run layout.k --format xml
<?xml version="1.0" encoding="UTF-8"?>
<root><layout android:orientation="vertical"><views><item android:id="@+id/name" android:text="Name"><hint>Enter your name</hint></item><item android:id="@+id/mail" android:text="Mail"><hint>Enter your mail</hint></item></views></layout></root>
```

The attributes without the decorator are still child elements. The decorator only changes the XML output: the YAML, JSON and TOML outputs are the same with and without it.

An XML attribute only holds text, so a decorated attribute whose value is `None` is left out, and one whose value is a list or a dict is written as a child element.

The decorated attributes are still written as child elements when:

- They are only decorated in a base schema. Declare them again with the decorator in the schema that the instance is created from.
- The schema instance is a document of `manifests.yaml_stream`.
- The schema instance is selected with `-S`/`--path_selector`.
