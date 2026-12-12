module.exports = {
    "env": {
        "browser": true,
        "es2021": true
    },
    "extends": [
        "eslint:recommended",
        "plugin:react/recommended",
        "plugin:@typescript-eslint/recommended"
    ],
    "parser": "@typescript-eslint/parser",
    "overrides": [
        {
            "env": {
                "node": true
            },
            "files": [
                ".eslintrc.{js,cjs}"
            ],
            "parserOptions": {
                "sourceType": "script"
            }
        }
    ],
    "parserOptions": {
        "ecmaVersion": "latest",
        "sourceType": "module"
    },
    "plugins": [
        "react",
        "@typescript-eslint"
    ],
    "settings": {
        "react": { "version": "detect" }
    },
    "rules": {
      "react/prop-types": "off", // props are typed with TypeScript
      "indent": [
          "error",
          4
      ],
      "linebreak-style": "off",
      "quotes": [
          "error",
          "double"
      ],
      "semi": [
          "error",
          "always"
      ]
    }
}
