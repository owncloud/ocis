Bugfix: Keep readable text on filled primary buttons when hovered

Filled primary buttons, such as the "New" button, switched their text and icon
to white on hover. In the light vault theme the hover background is a light
amber gradient, so the white text was hard to read.

The text and icon now keep the theme's primary contrast color on hover.
Outline buttons are unchanged.

https://github.com/owncloud/ocis/pull/13664
