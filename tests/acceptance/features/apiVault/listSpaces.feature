Feature: list spaces in vault
  As a user
  I want to list and filter spaces in vault
  So that I can access only the spaces available in vault

  Background:
    Given using spaces DAV path
    And these users have been created with default attributes:
      | username |
      | Alice    |
    And the administrator has assigned the role "Space Admin" to user "Alice" using the Graph API
    And keycloak user "Alice" has been set up in oCIS


  Scenario: vault and drive space listings should be isolated
    Given user "Alice" has created a space "drive-space" with the default quota using the Graph API
    And user "Alice" has created a space "vault-space" in vault with the default quota using the Graph API
    When user "Alice" lists all available spaces in vault via the Graph API
    Then the HTTP status code should be "200"
    And the JSON response should contain space called "vault-space" and match
      """
      {
        "type": "object",
        "required": [
          "driveType",
          "driveAlias",
          "name",
          "id",
          "quota",
          "root",
          "webUrl"
        ],
        "properties": {
          "name": {
            "type": "string",
            "enum": ["vault-space"]
          },
          "driveType": {
            "type": "string",
            "enum": ["project"]
          },
          "driveAlias": {
            "type": "string",
            "enum": ["project/vault-space"]
          },
          "id": {
            "type": "string",
            "enum": ["%space_id%"]
          },
          "quota": {
            "type": "object",
            "required": ["total", "state"],
            "properties": {
              "total": {
                "type": "number",
                "enum": [1000000000]
              },
              "state": {
                "type": "string",
                "enum": ["normal"]
              }
            }
          },
          "root": {
            "type": "object",
            "required": ["webDavUrl"],
            "properties": {
              "webDavUrl": {
                "type": "string",
                "enum": ["%base_url%/dav/spaces/%space_id%"]
              }
            }
          },
          "webUrl": {
            "type": "string",
            "enum": ["%base_url%/f/%space_id%"]
          }
        }
      }
      """
    And the json response should not contain a space with name "drive-space"
    When user "Alice" lists all available spaces via the Graph API
    Then the HTTP status code should be "200"
    And the JSON response should contain space called "drive-space" and match
      """
      {
        "type": "object",
        "required": [
          "driveType",
          "driveAlias",
          "name",
          "id",
          "quota",
          "root",
          "webUrl"
        ],
        "properties": {
          "name": {
            "type": "string",
            "enum": ["drive-space"]
          },
          "driveType": {
            "type": "string",
            "enum": ["project"]
          },
          "driveAlias": {
            "type": "string",
            "enum": ["project/drive-space"]
          },
          "id": {
            "type": "string",
            "enum": ["%space_id%"]
          },
          "quota": {
            "type": "object",
            "required": ["total", "state"],
            "properties": {
              "total": {
                "type": "number",
                "enum": [1000000000]
              },
              "state": {
                "type": "string",
                "enum": ["normal"]
              }
            }
          },
          "root": {
            "type": "object",
            "required": ["webDavUrl"],
            "properties": {
              "webDavUrl": {
                "type": "string",
                "enum": ["%base_url%/dav/spaces/%space_id%"]
              }
            }
          },
          "webUrl": {
            "type": "string",
            "enum": ["%base_url%/f/%space_id%"]
          }
        }
      }
      """
    And the json response should not contain a space with name "vault-space"


  Scenario: list vault spaces filtered by personal drive type
    When user "Alice" lists all available spaces in vault via the Graph API with query "$filter=driveType eq 'personal'"
    Then the HTTP status code should be "200"
    And the json response should contain a space "Alice Hansen" of type "personal" for user "Alice" in vault
    And the json response should only contain spaces of type "personal"
    When user "Alice" lists all available spaces via the Graph API with query "$filter=driveType eq 'personal'"
    Then the HTTP status code should be "200"
    And the json response should contain a space "Alice Hansen" of type "personal" for user "Alice" in drive
    And the json response should only contain spaces of type "personal"


  Scenario: list vault spaces filtered by project drive type
    Given user "Alice" has created a space "vault-space" in vault with the default quota using the Graph API
    And user "Alice" has created a space "drive-space" with the default quota using the Graph API
    When user "Alice" lists all available spaces in vault via the Graph API with query "$filter=driveType eq 'project'"
    Then the HTTP status code should be "200"
    And the json response should contain a space "vault-space" of type "project" in vault
    And the json response should not contain a space "drive-space" of type "project" created in drive in vault
    And the json response should not contain a space with name "Alice Hansen"
    And the json response should only contain spaces of type "project"
    When user "Alice" lists all available spaces via the Graph API with query "$filter=driveType eq 'project'"
    Then the HTTP status code should be "200"
    And the json response should contain a space "drive-space" of type "project" in drive
    And the json response should not contain a space "vault-space" of type "project" created in vault in drive
    And the json response should not contain a space with name "Alice Hansen"
    And the json response should only contain spaces of type "project"


  Scenario: list vault personal and project spaces via Graph API by using their space id
    Given user "Alice" has created a space "vault-space" in vault with the default quota using the Graph API
    When user "Alice" looks up the single space "Alice Hansen" in vault via the Graph API by using its id
    Then the HTTP status code should be "200"
    And the json response should contain a space "Alice Hansen" of type "personal" for user "Alice" in vault
    And the json response should not contain a space with name "vault-space"
    When user "Alice" looks up the single space "vault-space" in vault via the Graph API by using its id
    Then the HTTP status code should be "200"
    And the json response should contain a space "vault-space" of type "project" in vault
    And the json response should not contain a space with name "personal"


  Scenario: vault and drive spaces with the same name are isolated
    Given user "Alice" has created a space "same-space" with the default quota using the Graph API
    And user "Alice" has created a space "same-space" in vault with the default quota using the Graph API
    When user "Alice" lists all available spaces in vault via the Graph API
    Then the HTTP status code should be "200"
    And the json response should contain a space "same-space" of type "project" created in vault in vault
    And the json response should not contain a space "same-space" of type "project" created in drive in vault
    When user "Alice" lists all available spaces via the Graph API
    Then the HTTP status code should be "200"
    And the json response should contain a space "same-space" of type "project" created in drive in drive
    And the json response should not contain a space "same-space" of type "project" created in vault in drive

