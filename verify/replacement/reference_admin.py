"""Read a pinned reference admin form as a browser would submit it."""
from html.parser import HTMLParser


class AdminForm(HTMLParser):
    def __init__(self, document, form_id):
        super().__init__()
        self.form_id = form_id
        self.active = False
        self.fields = {}
        self.textarea = None
        self.select = None
        self.feed(document)
        assert self.fields, f"Reference admin form {form_id} was empty"

    def handle_starttag(self, tag, attributes):
        attrs = dict(attributes)
        if tag == "form":
            self.active = attrs.get("id") == self.form_id
        if not self.active:
            return
        name = attrs.get("name")
        if tag == "input" and name and "disabled" not in attrs:
            kind = attrs.get("type", "text")
            if kind in ("button", "file", "reset", "submit"):
                return
            if kind in ("checkbox", "radio") and "checked" not in attrs:
                return
            self.fields[name] = attrs.get("value", "on" if kind in ("checkbox", "radio") else "")
        elif tag == "textarea" and name and "disabled" not in attrs:
            self.textarea = name
            self.fields[name] = ""
        elif tag == "select" and name and "disabled" not in attrs:
            self.select = name
        elif tag == "option" and self.select and "selected" in attrs:
            self.fields.setdefault(self.select, []).append(attrs.get("value", ""))

    def handle_data(self, data):
        if self.active and self.textarea:
            self.fields[self.textarea] += data

    def handle_endtag(self, tag):
        if tag == "form":
            self.active = False
        elif tag == "select":
            self.select = None
        elif tag == "textarea":
            self.textarea = None
