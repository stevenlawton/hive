# Hive for Android

The office page in a WebView, with a notification when a Claude needs you.

    JAVA_HOME=/usr/lib/jvm/java-17-openjdk-amd64 flutter build apk --release --dart-define=HIVE_ADDRESS=<this machine>:8787

The APK is signed with this machine's debug key, so updates have to be built here.
