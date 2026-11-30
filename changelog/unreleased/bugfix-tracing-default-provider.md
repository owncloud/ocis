Bugfix: Keep one default tracer provider in the single binary

In the single binary, each service replaced the default tracer provider when it
started. The last service won. Code that has no tracer provider in its context
used this default provider. Its spans showed the name of another service.

Now `ocis server` sets the default tracer provider one time, with the service
name `ocis`. The services do not replace it. A service that runs alone still
sets its own default provider.

https://github.com/owncloud/ocis/pull/13619
