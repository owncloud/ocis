Bugfix: Fix button labels not matching their visible text

Some buttons in the web UI had an internal label that differed from the text
shown on them, and the connections panel of the federated sharing app used an
invalid attribute on its buttons. The internal labels of the user menu, the
search options, the new folder action, the space members button and the context
menu actions, the space details share button and the image preview zoom
reset button now match their visible text.

https://github.com/owncloud/ocis/pull/13879
