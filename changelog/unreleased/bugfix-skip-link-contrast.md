Bugfix: Make the skip link readable in all themes

The "Skip to main" link that appears when navigating with the keyboard used a
text color that does not match its background. In the dark themes and the high
contrast themes the text was almost invisible.

The link now uses the theme's brand text color, so it is readable in every
theme.

https://github.com/owncloud/ocis/pull/13671
