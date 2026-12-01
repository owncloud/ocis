Feature: list users in vault
  As an administrator
  I want to list, filter by role and search users quickly
  So that the Safe administration stays usable with many accounts

  Background:
    Given these users have been created with default attributes:
      | username |
      | Alice    |
      | Brian    |
      | Carol    |
      | David    |
    And the administrator has assigned the role "Admin" to user "Alice" using the Graph API
    And the administrator has assigned the role "Space Admin" to user "Brian" using the Graph API
    And the administrator has assigned the role "User" to user "Carol" using the Graph API
    And the administrator has assigned the role "User Light" to user "David" using the Graph API
    And keycloak user "Alice" has been set up in oCIS
    And keycloak user "Brian" has been set up in oCIS
    And keycloak user "Carol" has been set up in oCIS
    And keycloak user "David" has been set up in oCIS


  Scenario: admin user filters the user list by the admin role within a few seconds
    When the user "Alice" gets all users from vault with role "Admin" using the Graph API
    Then the HTTP status code should be "200"
    And the JSON data of the response should contain the user "Alice Hansen" in the item 'value'
      """
      {
        "type": "object",
        "required": ["displayName","id","onPremisesSamAccountName","accountEnabled","userType","identities"],
        "properties": {
          "id": {"pattern": "^%user_id_pattern%$"},
          "mail": {"const": "alice@example.org"},
          "onPremisesSamAccountName": {"const": "alice"},
          "accountEnabled": {"const": true},
          "userType": {"const": "Member"},
          "identities": {
            "type": "array",
            "minItems": 1,
            "maxItems": 1,
            "items": {
              "type": "object",
              "required": ["issuer","issuerAssignedId"],
              "properties": {
                "issuer": {"pattern": "^https://.+/realms/oCIS$"},
                "issuerAssignedId": {"pattern": "^%user_id_pattern%$"}
              }
            }
          }
        }
      }
      """
    And the JSON data of the response should not contain the user "Carol King" in the item 'value'
    And the JSON data of the response should not contain the user "Brian Murphy" in the item 'value'
    And the JSON data of the response should not contain the user "David Lopez" in the item 'value'


  Scenario: admin user filters the user list by the space admin role within a few seconds
    When the user "Alice" gets all users from vault with role "Space Admin" using the Graph API
    Then the HTTP status code should be "200"
    And the JSON data of the response should contain the user "Brian Murphy" in the item 'value'
      """
      {
        "type": "object",
        "required": ["displayName","id","onPremisesSamAccountName","accountEnabled","userType","identities"],
        "properties": {
          "id": {"pattern": "^%user_id_pattern%$"},
          "mail": {"const": "brian@example.org"},
          "onPremisesSamAccountName": {"const": "brian"},
          "accountEnabled": {"const": true},
          "userType": {"const": "Member"},
          "identities": {
            "type": "array",
            "minItems": 1,
            "maxItems": 1,
            "items": {
              "type": "object",
              "required": ["issuer","issuerAssignedId"],
              "properties": {
                "issuer": {"pattern": "^https://.+/realms/oCIS$"},
                "issuerAssignedId": {"pattern": "^%user_id_pattern%$"}
              }
            }
          }
        }
      }
      """
    And the JSON data of the response should not contain the user "Carol King" in the item 'value'
    And the JSON data of the response should not contain the user "Alice Hansen" in the item 'value'
    And the JSON data of the response should not contain the user "David Lopez" in the item 'value'


  Scenario: admin user filters the user list by the user role within a few seconds
    When the user "Alice" gets all users from vault with role "User" using the Graph API
    Then the HTTP status code should be "200"
    And the JSON data of the response should contain the user "Carol King" in the item 'value'
      """
      {
        "type": "object",
        "required": ["displayName","id","onPremisesSamAccountName","accountEnabled","userType","identities"],
        "properties": {
          "id": {"pattern": "^%user_id_pattern%$"},
          "mail": {"const": "carol@example.org"},
          "onPremisesSamAccountName": {"const": "carol"},
          "accountEnabled": {"const": true},
          "userType": {"const": "Member"},
          "identities": {
            "type": "array",
            "minItems": 1,
            "maxItems": 1,
            "items": {
              "type": "object",
              "required": ["issuer","issuerAssignedId"],
              "properties": {
                "issuer": {"pattern": "^https://.+/realms/oCIS$"},
                "issuerAssignedId": {"pattern": "^%user_id_pattern%$"}
              }
            }
          }
        }
      }
      """
    And the JSON data of the response should not contain the user "Alice Hansen" in the item 'value'
    And the JSON data of the response should not contain the user "Brian Murphy" in the item 'value'
    And the JSON data of the response should not contain the user "David Lopez" in the item 'value'


  Scenario: admin user filters the user list by the user light role within a few seconds
    When the user "Alice" gets all users from vault with role "User Light" using the Graph API
    Then the HTTP status code should be "200"
    And the JSON data of the response should contain the user "David Lopez" in the item 'value'
      """
      {
        "type": "object",
        "required": ["displayName","id","onPremisesSamAccountName","accountEnabled","userType","identities"],
        "properties": {
          "id": {"pattern": "^%user_id_pattern%$"},
          "mail": {"const": "david@example.org"},
          "onPremisesSamAccountName": {"const": "david"},
          "accountEnabled": {"const": true},
          "userType": {"const": "Member"},
          "identities": {
            "type": "array",
            "minItems": 1,
            "maxItems": 1,
            "items": {
              "type": "object",
              "required": ["issuer","issuerAssignedId"],
              "properties": {
                "issuer": {"pattern": "^https://.+/realms/oCIS$"},
                "issuerAssignedId": {"pattern": "^%user_id_pattern%$"}
              }
            }
          }
        }
      }
      """
    And the JSON data of the response should not contain the user "Carol King" in the item 'value'
    And the JSON data of the response should not contain the user "Brian Murphy" in the item 'value'
    And the JSON data of the response should not contain the user "Alice Hansen" in the item 'value'


  Scenario: administrator searches users by name within a few seconds
    When user "Alice" searches for user in vault "%22Brian%20Murphy%22" using Graph API
    Then the HTTP status code should be "200"
    And the JSON data of the response should contain the user "Brian Murphy" in the item 'value'
      """
      {
        "type": "object",
        "required": ["displayName","id","onPremisesSamAccountName","accountEnabled","userType","identities"],
        "properties": {
          "id": {"pattern": "^%user_id_pattern%$"},
          "mail": {"const": "brian@example.org"},
          "onPremisesSamAccountName": {"const": "brian"},
          "accountEnabled": {"const": true},
          "userType": {"const": "Member"},
          "identities": {
            "type": "array",
            "minItems": 1,
            "maxItems": 1,
            "items": {
              "type": "object",
              "required": ["issuer","issuerAssignedId"],
              "properties": {
                "issuer": {"pattern": "^https://.+/realms/oCIS$"},
                "issuerAssignedId": {"pattern": "^%user_id_pattern%$"}
              }
            }
          }
        }
      }
      """
    And the JSON data of the response should not contain the user "Carol King" in the item 'value'
    And the JSON data of the response should not contain the user "David Lopez" in the item 'value'
    And the JSON data of the response should not contain the user "Alice Hansen" in the item 'value'


  Scenario: administrator searches users by a name shared by many accounts within a few seconds
    When user "Alice" searches for user in vault "bri" using Graph API
    Then the HTTP status code should be "200"
    And the JSON data of the response should contain the user "Brian Murphy" in the item 'value'
      """
      {
        "type": "object",
        "required": ["displayName","id","onPremisesSamAccountName","accountEnabled","userType","identities"],
        "properties": {
          "id": {"pattern": "^%user_id_pattern%$"},
          "mail": {"const": "brian@example.org"},
          "onPremisesSamAccountName": {"const": "brian"},
          "accountEnabled": {"const": true},
          "userType": {"const": "Member"},
          "identities": {
            "type": "array",
            "minItems": 1,
            "maxItems": 1,
            "items": {
              "type": "object",
              "required": ["issuer","issuerAssignedId"],
              "properties": {
                "issuer": {"pattern": "^https://.+/realms/oCIS$"},
                "issuerAssignedId": {"pattern": "^%user_id_pattern%$"}
              }
            }
          }
        }
      }
      """
    And the JSON data of the response should not contain the user "Carol King" in the item 'value'
    And the JSON data of the response should not contain the user "David Lopez" in the item 'value'
    And the JSON data of the response should not contain the user "Alice Hansen" in the item 'value'
