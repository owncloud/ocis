# IDP

This service provides a builtin minimal OpenID Connect provider based on [LibreGraph Connect (lico)](https://github.com/libregraph/lico) for ocis.

It is mainly targeted at smaller installations. For larger setups it is recommended to replace IDP with an external OpenID Connect Provider.

By default, it is configured to use the ocis IDM service as its LDAP backend for looking up and authenticating users. Other backends like an external LDAP server can be configured via a set of [enviroment variables](https://owncloud.dev/services/idp/configuration/#environment-variables).

Note that translations provided by the IDP service are not maintained via ownCloud but part of the embedded  [LibreGraph Connect Identifier](https://github.com/libregraph/lico/tree/master/identifier) package.

## Post-quantum token signatures

The built-in provider supports ML-DSA-44, ML-DSA-65 and ML-DSA-87 for
OpenID Connect token signatures. PS256 is the default. To opt in, set
`IDP_SIGNING_METHOD` to the desired algorithm and point
`IDP_SIGNING_PRIVATE_KEY_FILES` at a matching PKCS#8 PEM private key readable
by the identity service. Give the new key a distinct `IDP_SIGNING_KID`.
The provider advertises the algorithm in discovery and serves its public
key in the JSON Web Key Set using the RFC 9964 AKP format.

Check that each relying client supports the chosen algorithm and that the
HTTP header limits on its route accommodate the larger bearer tokens.
During rotation, retain the previous public key under its original key ID in
`IDP_VALIDATION_KEYS_PATH` until tokens signed by that key expire.
