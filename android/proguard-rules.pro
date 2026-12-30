# gomobile binds these JNI entry points and callbacks by name.
-keep class go.** { *; }
-keep class protocol.** { *; }
-keep interface protocol.** { *; }
-keep class ** implements protocol.Source { *; }
