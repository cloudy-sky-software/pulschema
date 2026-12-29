[![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/cloudy-sky-software/pulschema)

# Pulschema

Pul(umi) schema from API specs. Learn how to generate a provider using this library: https://buttondown.email/css-blog/archive/create-a-pulumi-provider-from-openapi-spec/. This library is the first part required to fully implement a native Pulumi provider purely based on OpenAPI specs. To use the Pulumi schema successfully, you
will need to construct HTTP requests based on the resource inputs given by the user. You should consider
using [`pulumi-provider-framework`](https://github.com/cloudy-sky-software/pulumi-provider-framework) for that.

Use the [template repo](https://github.com/cloudy-sky-software/pulumi-provider-template) to get started quickly.

## What Is This?

This module is a library that can convert an OpenAPI spec to a Pulumi schema spec.
From there, using Pulumi's codegen tools, one can generate the necessary language
SDKs for a provider.

## Conversion reports

When your provider calls `GatherResourcesFromAPI`, Pulschema writes `conversion.json` and
`conversion.html` to `reports/` in the process working directory. To use a different directory,
set `ReportOutputDir` on the provider's existing `OpenAPIContext` before conversion:

```go
ctx.ReportOutputDir = "build/reports"
metadata, doc, err := ctx.GatherResourcesFromAPI(csharpNamespaces)
```

Pulschema creates the directory if needed and replaces the files on each run. Use separate
directories for concurrent conversions. `ctx.Report` also holds the result in memory. Reports
reflect the provider's actual conversion options and exclude later edits to the generated schema.
If conversion returns an error, the reports contain `errors` instead of partial mappings.
`GatherResourcesFromAPI` also returns an error if it cannot write the reports.

JSON version 1 lists each method and path under `operations`, with its `operationId`, status
(`converted`, `excluded` or `skipped`), a reason for any gap, and `outputs`. Each output names
an actual resource or invoke token and the local `types` reachable from its inputs and outputs.
For example, `GET /v1/things/{id}` maps to both `cloud:things/v1:Thing` and
`cloud:things/v1:getThing`. Shared types appear under each consumer; resource query parameters
include only the branches mapped to that operation. A mapping does not imply that every OpenAPI
field was preserved. Check `diagnostics` for conversion decisions, fallbacks and warnings.

To receive diagnostics during conversion, register callbacks before calling
`GatherResourcesFromAPI`. They run synchronously in registration order, alongside the
built-in report and `glog` sinks. Filtering `glog` output does not filter other sinks.

```go
ctx.DiagnosticSinks = append(ctx.DiagnosticSinks, func(d pkg.Diagnostic) {
    fmt.Printf("%s [%s] %s\n", d.Level, d.Code, d.Message)
})
```

Each callback receives a value with a `Level` (`note`, `debug`, `info`, or `warning`),
`Code`, and formatted `Message`. These are the conversion decisions, fallbacks and
warnings in `diagnostics`, not routine progress logs or returned errors.

The HTML report shows 12 operations per page. Filter by endpoint, operation ID, status or token.
The Sankey uses Apache ECharts from a pinned CDN URL, with SHA-384 Subresource Integrity for
its bytes and a fresh Content Security Policy nonce for scripts. The table remains available offline.

## Features

-   Handles discriminated types
-   Handles `AllOf`, `OneOf`, `AnyOf`
-   Creates a metadata map for resource type tokens that map to CRUD operations
-   Generates schema for Pulumi functions, aka invokes, from `GET` methods and, optionally, standalone mutations
-   Maps path params as required inputs in the resource schema for easier mapping of inputs
    to HTTP requests
-   Maps query params to a `queryParams` input on resources and functions (see below)

### Action Invokes

Action invokes expose standalone mutations (`POST`, `PATCH`, `DELETE`, or `PUT`) as Pulumi functions
instead of managed resources. To opt in, set `ProcessMutationOnlyResourcesAsInvokes: new(true)`
on `pkg.OpenAPIContext` before calling `GatherResourcesFromAPI`. The option is off by default.

Pulschema converts a generated resource token only if its metadata has no read (`R`) mapping
and exactly one mutation mapping (`C`, `U`, `D` or `P`). It leaves `GET` invokes unchanged and
skips tokens listed in `AllowedResourcesWithoutReadEndpoint`. It replaces the resource token
with `<package>:<module>:execute<ResourceName>` and moves the single endpoint mapping to that
function token in the existing `crudMap`. The provider must use that mapping to dispatch the invoke.

For example, the [test spec](pkg/testdata/action_invokes.yml) defines `POST /v2/fakeResource/{parent_id}/action`
with operation ID `fake_resource_action` and a required `do_it` request body property. It generates
`fake-package:fakeresource/v2:executeFakeResourceAction` with two required string inputs: `parentId`
(the path parameter) and `doIt` (the body property). Callers supply path parameters explicitly because
there is no resource state to supply them.

### Query Params

Every resource and function gets an optional `queryParams` input. Each endpoint gets its own
type with a property for every `in: query` param defined in the spec (path-level params included),
plus an `additionalParams` map of strings for arbitrary query params that aren't in the spec.

-   **GET functions** (`get*`/`list*`): `queryParams` refers to a `<FuncName>QueryParams` type, for example
    `GetWidgetQueryParams`.
-   **Resources**: `queryParams` refers to a `<Resource>QueryParams` type that has one property per mapped
    CRUD operation: `create`, `read`, `update` (PATCH), `put` (PUT) and `delete`. Each of these refers to a
    `<Resource><Op>QueryParams` type, for example `WidgetDeleteQueryParams`. `queryParams` is also an output
    property, so providers can read it from state during Read and Delete.
-   **Action invokes**: `queryParams` uses the resource-style type with just the mapped operation.

`queryParams` (and the operation property) is required only if the endpoint has a required query param.

Query param names are converted to camelCase in the schema. Like other properties, renamed query
params are recorded in the `sdkToApiNameMap` and `apiToSdkNameMap` metadata. Providers use them to
map the properties of `queryParams` back to the API's query param names when building the request URL.

## OpenAPI Conformance

This library does not convert OpenAPI specs without certain required modifications.
That is, you'll need to standardize your OpenAPI spec with the following rules.
This is required since the OpenaPI docs created by cloud providers aren't always perfect.

**NEW**: Refer to the [conformance repo](https://github.com/cloudy-sky-software/cloud-provider-api-conformance) for the rules related to the OpenAPI spec.

## Development

- Run `make ensure` to restore/cleanup dependencies.
- Run `make lint` to run `golangci-lint` rules.
- Run `make test` to run all the tests.

## Credits

This library would not be possible without these wonderful creations.

- https://github.com/getkin/kin-openapi - Used by the core of this library to parse and walk-through the OpenAPI doc.
- https://github.com/pulumi/pulumi-aws-native - Served as an example of a native Pulumi provider that has solved some problems.
- https://github.com/pulumi/pulumi-kubernetes - Served as a source for how to approach the conversion from OpenAPI to
  Pulumi schema.
