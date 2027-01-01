import { useEffect, useState } from 'react';
import { ActivityIndicator, FlatList, Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import type { RunnerClient } from '@lazybox/client-core';
import { readInspection, type Snapshot, type ReviewItem } from '../models/inspection';
import { IconButton } from './kit';
import { mono, space, useTheme } from './theme';

type Props = { api: RunnerClient; sessionId: string; collectionId: string; foreground: boolean; close(): void };

// Read only on open, explicit refresh or return from background. Opening a file
// must never silently replace the patch under review as the agent edits it.
export function Inspection({ api, sessionId, collectionId, foreground, close }: Props) {
  const theme = useTheme(), insets = useSafeAreaInsets();
  const [files, setFiles] = useState(false);
  const [item, select] = useState<ReviewItem>();
  const [revision, reload] = useState(0);
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    setSnapshot(undefined); setFailed(false);
    if (!foreground) return;
    const control = new AbortController();
    void readInspection(api, sessionId, collectionId, files, item, control.signal).then(value => { if (!control.signal.aborted) setSnapshot(value); },
      () => { if (!control.signal.aborted) setFailed(true); });
    return () => control.abort();
  }, [api, sessionId, collectionId, foreground, files, item, revision]);
  const reset = () => { setSnapshot(undefined); setFailed(false); };
  return <View testID="inspection" style={{ flex: 1, paddingBottom: insets.bottom, backgroundColor: theme.sunken }}>
    <View style={[styles.bar, { borderColor: theme.line }]}>
      {item ? <IconButton icon="chevron.left" label="Back to list" onPress={() => { reset(); select(undefined); }}/> : null}
      <Text accessibilityRole="header" numberOfLines={2} style={{ flex: 1, fontWeight: '600', color: theme.textStrong, fontSize: 17 }}>{item?.title || 'Review'}</Text>
      <IconButton icon="arrow.clockwise" label="Refresh review" onPress={() => reload(n => n + 1)}/>
      <IconButton icon="xmark" label="Close review" testID="close-review" onPress={close}/>
    </View>
    {!item && <View style={styles.tabs}>{['Commands', 'Workspace changes'].map((title, i) =>
      <Pressable key={title} accessibilityRole="tab" accessibilityState={{ selected: files === !!i }}
        style={[styles.tab, { backgroundColor: files === !!i ? theme.selected : theme.surface }]}
        onPress={() => { if (files !== !!i) { reset(); setFiles(!!i); } }}>
        <Text style={{ color: files === !!i ? theme.accent : theme.secondary, fontWeight: '600' }}>{title}</Text>
      </Pressable>)}</View>}
    {failed ? <Text accessibilityRole="alert" style={{ padding: space.l, color: theme.warn }}>Couldn’t load this snapshot. Refresh to retry.</Text>
      : !snapshot ? <ActivityIndicator style={{ margin: space.l }} color={theme.accent}/>
      : <>
        {snapshot.warnings.map(line => <Text key={line} style={{ color: theme.secondary, margin: space.s }}>{line}</Text>)}
        {item ? <ScrollView key={item.key} contentContainerStyle={{ padding: space.m }}>
          <Text selectable style={{ fontFamily: mono, color: theme.codeText, fontSize: 13, lineHeight: 20 }}>{item.kind === 'diff' ? snapshot.output?.split('\n').map((line, i) =>
            <Text key={i} style={{ color: line.startsWith('+') ? theme.ok : line.startsWith('-') ? theme.danger : line.startsWith('@@') ? theme.accent : theme.text }}>{i ? '\n' : ''}{line}</Text>) : snapshot.output}</Text>
        </ScrollView> : <FlatList data={snapshot.items} keyExtractor={row => row.key}
          ListEmptyComponent={<Text style={{ color: theme.muted, padding: space.l }}>{files ? 'No changes listed' : 'No commands yet'}</Text>}
          renderItem={({ item: row }) => <Pressable accessibilityRole="button" onPress={() => { reset(); select(row); }}
            style={({ pressed }) => [styles.row, { backgroundColor: pressed ? theme.pressed : theme.surface, borderColor: theme.lineSubtle }]}>
            <Text style={{ color: theme.textStrong, fontSize: 15, fontWeight: '500' }}>{row.title}</Text>
            <Text style={{ color: row.failed ? theme.danger : theme.secondary, fontSize: 13 }}>{row.detail}</Text>
          </Pressable>}/>}
      </>}
  </View>;
}

const styles = StyleSheet.create({
  bar: { flexDirection: 'row', alignItems: 'center', paddingHorizontal: space.m, minHeight: 56, borderBottomWidth: StyleSheet.hairlineWidth },
  tabs: { flexDirection: 'row', gap: space.xs, margin: space.s },
  tab: { flex: 1, alignItems: 'center', justifyContent: 'center', borderRadius: 8, minHeight: 44, padding: space.xs },
  row: { padding: space.l, gap: space.xs, borderBottomWidth: StyleSheet.hairlineWidth },
});
