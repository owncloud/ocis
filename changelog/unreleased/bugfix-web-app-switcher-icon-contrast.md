Bugfix: Make app switcher icons readable in every theme

The icons on the colored tiles in the app switcher took their color from the
theme instead of from the tile. Depending on the theme this put white icons on
light tiles, or a black icon on the dark Admin Settings tile, which made them
hard or impossible to see.

Each icon is now black or white, whichever contrasts better with its own tile.

https://github.com/owncloud/ocis/pull/13718
