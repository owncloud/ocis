Bugfix: Open documents in Collabora for editing

Documents could open read-only in Collabora even when the user was
allowed to edit them. Newer Collabora versions offer separate view and
edit URLs for the same file type, where the view URL forces read-only
mode. We now use the edit URL whenever the document is opened for
editing.

https://github.com/owncloud/ocis/pull/13695
