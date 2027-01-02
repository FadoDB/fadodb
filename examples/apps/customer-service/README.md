# Customer service

Orders of customers and what they complain about, served by sales and
by an agent customers call. The guide
[Let an agent serve people outside the company](../../../docs/manual/guides/serve-outside-callers.md)
shows these files and plays them, row by row.

| File | What it is |
|---|---|
| [`app.json`](app.json) | the app `CustomerService` |
| [`order.json`](order.json) | the class `Order`: read by sales, and by whoever acts for its customer |
| [`complaint.json`](complaint.json) | the class `Complaint`: filed by anybody, read by sales and by whoever acts for its customer, its handler by sales alone |

## Who is in it

| Who | What the database knows of them |
|---|---|
| sales | the group `sales`: they make, ship and cancel orders, answer complaints, and read everything |
| the agent customers call | a user of the kind `agent`, marked `outside`, in no group the classes name. On its own it files a complaint, as anybody may, and reads nothing. It is shown nobody of the company: not the users, not who changed a document, not a comment |
| a customer | no user at all: an id the company keeps, in the variable `customer` of an order and of a complaint |

The agent reads a customer's orders, cancels one and files a complaint
in the customer's name only while a `Substitution` says that it acts
for that customer: `by` the agent, `for` the customer's id, with an
`until` and the two classes. A database administrator records it, with
a reason, once the company has checked who is calling.

## What it does not do

The engine checks the substitution, not the caller. Checking who is
calling is the company's own today. A pass for one call, a code sent
to the customer and a record of what was told to whom are planned,
after 1.0; the guide says so under "What is not there yet".
