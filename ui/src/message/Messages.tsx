import Grid from '@mui/material/Grid';
import Typography from '@mui/material/Typography';
import React from 'react';
import {useParams} from 'react-router';
import DefaultPage from '../common/DefaultPage';
import Button from '@mui/material/Button';
import Message from './Message';
import {AllMessages, MessageHistory} from './MessagesStore';
import {observer} from 'mobx-react-lite';
import {IMessage} from '../types';
import ConfirmDialog from '../common/ConfirmDialog';
import LoadingSpinner from '../common/LoadingSpinner';
import {useStores} from '../stores';
import {Virtuoso} from 'react-virtuoso';
import {PushMessageDialog} from './PushMessageDialog';
import {enqueueSnackbar} from 'notistack';

const UndoAutoHideMs = 5000;

const Messages = observer(({history = false}: {history?: boolean}) => {
    const {id} = useParams<{id: string}>();
    const appId = history ? MessageHistory : id == null ? AllMessages : parseInt(id, 10);

    const [purge, setPurge] = React.useState<IMessage>();
    const [deleteAll, setDeleteAll] = React.useState(false);
    const [pushMessageOpen, setPushMessageOpen] = React.useState(false);
    const [isLoadingMore, setLoadingMore] = React.useState(false);
    const {messagesStore, appStore} = useStores();
    const messages = messagesStore.get(appId);
    const hasMore = messagesStore.canLoadMore(appId);
    const name = history ? 'History' : appStore.getName(appId);
    const hasMessages = messages.length !== 0;
    const expandedState = React.useRef<Record<number, boolean>>({});
    const app = appId < 0 ? undefined : appStore.getByIDOrUndefined(appId);

    const deleteMessage = (message: IMessage) => {
        const key = enqueueSnackbar({
            message: 'Message deleted',
            variant: 'info',
            action: () => (
                <Button
                    color="inherit"
                    size="small"
                    onClick={() => messagesStore.cancelPendingDelete(message)}>
                    Undo
                </Button>
            ),
            disableWindowBlurListener: true,
            transitionDuration: {enter: 0, exit: 0},
            autoHideDuration: UndoAutoHideMs,
            onExited: () => messagesStore.removeSingle(message),
        });
        messagesStore.addPendingDelete({message, key});
    };

    const loaded = messagesStore.loaded(appId);
    React.useEffect(() => {
        if (!loaded) {
            messagesStore.loadMore(appId);
        }
    }, [appId, loaded, messagesStore]);

    React.useEffect(
        () => (history ? messagesStore.clearHistory : undefined),
        [history, messagesStore]
    );

    const renderMessage = (_index: number, message: IMessage) => (
        <Message
            key={message.id}
            fDelete={history ? undefined : () => deleteMessage(message)}
            history={
                history
                    ? {
                          deletedAt: message.deletedAt,
                          restore: () => messagesStore.changeHistory(message, 'restore'),
                          purge: () => setPurge(message),
                      }
                    : undefined
            }
            onExpand={(expanded) => (expandedState.current[message.id] = expanded)}
            title={message.title}
            date={message.date}
            appName={appStore.getName(message.appid)}
            expanded={expandedState.current[message.id] ?? false}
            content={message.message}
            image={message.image}
            extras={message.extras}
            priority={message.priority}
        />
    );

    const checkIfLoadMore = () => {
        if (!isLoadingMore && messagesStore.canLoadMore(appId)) {
            setLoadingMore(true);
            messagesStore.loadMore(appId).then(() => setLoadingMore(false));
        }
    };

    const messageFooter = () => {
        if (hasMore) {
            return <LoadingSpinner />;
        }
        if (hasMessages) {
            return label("You've reached the end");
        }
        return null;
    };

    const renderMessages = () => (
        <Virtuoso
            id="messages"
            style={{width: '100%'}}
            useWindowScroll
            totalCount={messages.length}
            endReached={checkIfLoadMore}
            data={messages}
            itemContent={renderMessage}
            components={{
                Footer: messageFooter,
                EmptyPlaceholder: () => label('No messages'),
            }}
        />
    );
    const label = (text: string) => (
        <Grid size={{xs: 12}}>
            <Typography variant="caption" component="div" gutterBottom align="center">
                {text}
            </Typography>
        </Grid>
    );
    return (
        <DefaultPage
            title={name}
            rightControl={
                <div>
                    {app && (
                        <Button
                            id="push-message"
                            variant="contained"
                            color="primary"
                            onClick={() => setPushMessageOpen(true)}
                            style={{marginRight: 5}}>
                            Push Message
                        </Button>
                    )}
                    <Button
                        id="refresh-all"
                        variant="contained"
                        color="primary"
                        onClick={() =>
                            history
                                ? messagesStore.refreshHistory()
                                : messagesStore.refreshByApp(appId)
                        }
                        style={{marginRight: 5}}>
                        Refresh
                    </Button>
                    {!history && (
                        <Button
                            id="delete-all"
                            variant="contained"
                            disabled={!hasMessages}
                            color="primary"
                            onClick={() => {
                                setDeleteAll(true);
                            }}>
                            Delete All
                        </Button>
                    )}
                </div>
            }>
            {history &&
                label(
                    'Deleted messages are removed automatically after the server’s retention period.'
                )}
            {!loaded ? <LoadingSpinner /> : renderMessages()}

            {purge && history && (
                <ConfirmDialog
                    title="Delete permanently?"
                    text={`“${purge.title}” will be removed from History. This cannot be undone.`}
                    fClose={() => setPurge(undefined)}
                    fOnSubmit={() => messagesStore.changeHistory(purge, 'purge')}
                />
            )}
            {deleteAll && !history && (
                <ConfirmDialog
                    title="Confirm Delete"
                    text="Move all messages to History?"
                    fClose={() => setDeleteAll(false)}
                    fOnSubmit={() => messagesStore.removeByApp(appId)}
                />
            )}
            {pushMessageOpen && app && (
                <PushMessageDialog
                    appName={app.name}
                    defaultPriority={app.defaultPriority}
                    fClose={() => setPushMessageOpen(false)}
                    fOnSubmit={(message, title, priority) =>
                        messagesStore.sendMessage(app.id, message, title, priority)
                    }
                />
            )}
        </DefaultPage>
    );
});

export default Messages;
