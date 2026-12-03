Bugfix: Show the correct service name in some traces of the single binary

When you run `ocis server`, all services run in one process. Each service
set the global tracer provider when it started. The last service to start
replaced the provider of the other services.

Some spans do not get a tracer provider from the request. These spans used
the global provider. In a trace, they showed the service name of the last
service that started. This name was often wrong.

Now `ocis server` sets the global tracer provider one time, before it starts
the services. The provider has the service name `ocis`. The services do not
replace it. Spans that have no provider in the request show the service name
`ocis`.

A service that you run alone, for example `ocis storage-users server`, still
sets its own global tracer provider. This behavior does not change.

https://github.com/owncloud/ocis/pull/13619
