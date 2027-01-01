# Sample apps

Each folder here is one small app, as the files the engine takes:

- `app.json`: the app, the document `DefineApp` and `define_app` take;
- one file for each class of the app, the document `DefineClass` and
  `define_class` take. Classes of one app may name each other, so they
  are defined together, with `DefineClasses` or `define_classes`;
- `README.md`: what the app is for, who the people in it are, and the
  guide of the manual that plays it.

An app holds no users and no groups: the README names the groups its
classes speak of, and whoever runs the database puts people in them.

`TestExampleApps` in `fado/` defines every folder on each push, the
app first and then its classes together, so a sample that no longer
holds against the engine fails there. A sample that a guide of the
manual shows is held to the guide too, by the guide's own test: the
page and the files say the same.

| App | What it shows | Guide |
|---|---|---|
| [`customer-service`](customer-service/) | an agent that customers call reads an order, and acts on it, only while it acts for the customer whose order it is | [Let an agent serve people outside the company](../../docs/manual/guides/serve-outside-callers.md) |

The single sample classes the skills draw on are under
[`../classes/`](../classes/).
