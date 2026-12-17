Bugfix: Remove duplicate tab stop on app store tiles

Each app store tile linked to the app details twice, once from the image and
once from the title. For apps without a cover image, the image link had no
text at all. The image now stays clickable but is skipped when tabbing
through the list, leaving the title as the single link per tile.

https://github.com/owncloud/ocis/pull/13796
