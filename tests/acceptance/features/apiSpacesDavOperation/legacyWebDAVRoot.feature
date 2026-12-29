Feature: minimal PROPFIND on the legacy WebDAV root
  As a user
  I want a minimal PROPFIND on the legacy WebDAV root to be answered without loading the storage
  So that many clients sending it regularly do not overload the storage

  Background:
    Given user "Alice" has been created with default attributes


  Scenario Outline: minimal PROPFIND with depth 0 on the legacy WebDAV root
    When user "Alice" sends HTTP method "PROPFIND" to URL "<url>" with body "<d:propfind xmlns:d='DAV:'><d:prop><d:getlastmodified/></d:prop></d:propfind>" and headers
      | header | value          |
      | Depth  | 0              |
      | Prefer | return=minimal |
    Then the HTTP status code should be "207"
    And the following headers should be set
      | header              | value          |
      | Preference-Applied  | return=minimal |
    And the value of the item "/d:multistatus/d:response/d:status" in the response should be "HTTP/1.1 200 OK"
    And the value of the item "/d:multistatus/d:response/d:href" in the response should be "<url>"
    And the item "/d:multistatus/d:response/d:propstat" in the response should not exist
    Examples:
      | url                 |
      | /remote.php/webdav/ |
      | /webdav/            |


  Scenario Outline: PROPFIND with depth 0 on the legacy WebDAV root without "Prefer: return=minimal"
    When user "Alice" sends HTTP method "PROPFIND" to URL "<url>" with body "<d:propfind xmlns:d='DAV:'><d:prop><d:getlastmodified/></d:prop></d:propfind>" and headers
      | header | value |
      | Depth  | 0     |
    Then the HTTP status code should be "207"
    And the value of the item "/d:multistatus/d:response/d:propstat/d:status" in the response should be "HTTP/1.1 200 OK"
    And the xml response should contain a property "d:getlastmodified"
    Examples:
      | url                 |
      | /remote.php/webdav/ |
      | /webdav/            |


  Scenario Outline: minimal PROPFIND with depth 1 on the legacy WebDAV root
    When user "Alice" sends HTTP method "PROPFIND" to URL "<url>" with body "<d:propfind xmlns:d='DAV:'><d:prop><d:getlastmodified/></d:prop></d:propfind>" and headers
      | header | value          |
      | Depth  | 1              |
      | Prefer | return=minimal |
    Then the HTTP status code should be "207"
    And the value of the item "/d:multistatus/d:response/d:propstat/d:status" in the response should be "HTTP/1.1 200 OK"
    And the item "/d:multistatus/d:response/d:status" in the response should not exist
    Examples:
      | url                 |
      | /remote.php/webdav/ |
      | /webdav/            |

  @env-config
  Scenario Outline: minimal PROPFIND with depth 0 on the legacy WebDAV root returns the properties when resolving them is enabled
    Given the config "OCDAV_RESOLVE_LEGACY_ROOT_PROPERTIES" has been set to "true" for "ocdav" service
    When user "Alice" sends HTTP method "PROPFIND" to URL "<url>" with body "<d:propfind xmlns:d='DAV:'><d:prop><d:getlastmodified/></d:prop></d:propfind>" and headers
      | header | value          |
      | Depth  | 0              |
      | Prefer | return=minimal |
    Then the HTTP status code should be "207"
    And the value of the item "/d:multistatus/d:response/d:propstat/d:status" in the response should be "HTTP/1.1 200 OK"
    And the xml response should contain a property "d:getlastmodified"
    Examples:
      | url                 |
      | /remote.php/webdav/ |
      | /webdav/            |
