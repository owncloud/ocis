Bugfix: Keep translations when a text is used with and without context

Some texts in the web UI are translated with a context in one part of the
application and without one in another. When the translation catalogues were
combined, one of the two variants overwrote the other, so the lost variant was
shown untranslated in English. This affected, among others, the space status
in the spaces list and several "Close", "Personal", "Public link" and "Show
context menu" labels.

Both variants are now kept when the catalogues are combined.

https://github.com/owncloud/ocis/pull/13623
