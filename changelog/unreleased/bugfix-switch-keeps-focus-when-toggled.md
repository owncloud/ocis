Bugfix: Keep keyboard focus on a switch after toggling it

Toggling a switch with the keyboard, for example in the files view settings,
made it lose keyboard focus, so pressing Tab started over from the same switch.
The switch now stays focused after it is toggled and Tab moves on to the next
control.

https://github.com/owncloud/ocis/pull/13731
