Enhancement: Add a branded email template example

We've added an ownCloud branded email template set to the `ocis_full`
deployment example. It uses the brand palette, font stack and tagline, an
inline logo and a styled call to action. It is small, has no remote images,
links or scripts, and keeps text and HTML parts in sync.

The template is opt-in: enable `BRANDED_EMAIL=:notifications_branded_template.yml`
in the example `.env` file, which mounts the template folder read-only and sets
`NOTIFICATIONS_EMAIL_TEMPLATE_PATH`. The embedded default templates are
unchanged. Tests in the notifications service render the shipped files for all
messages and locales.

https://github.com/owncloud/ocis/tree/master/deployments/examples/ocis_full
