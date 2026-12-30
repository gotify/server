import {BaseStore} from '../common/BaseStore';
import {
    action,
    computed,
    IComputedValue,
    IObservableArray,
    observable,
    reaction,
    runInAction,
} from 'mobx';
import axios, {AxiosResponse} from 'axios';
import * as config from '../config';
import {SnackReporter} from '../snack/SnackManager';
import {IApplication, IMessage, IPagedMessages} from '../types';
import {closeSnackbar, SnackbarKey} from 'notistack';

export const AllMessages = -1;
export const MessageHistory = -2;

interface MessagesState {
    messages: IObservableArray<IMessage>;
    hasMore: boolean;
    nextSince: number;
    loaded: boolean;
    loading: boolean;
}

interface PendingDelete {
    key: SnackbarKey;
    message: IMessage;
}

export class MessagesStore {
    @observable private accessor state: Record<string, MessagesState> = {};
    @observable private accessor pendingDeletes: Map<number, PendingDelete> = observable.map();

    public constructor(
        private readonly appStore: BaseStore<IApplication>,
        private readonly snack: SnackReporter
    ) {
        reaction(() => appStore.getItems(), this.createEmptyStatesForApps);
    }

    private stateOf = (appId: number, create = true) => {
        if (!this.state[appId] && create) {
            this.state[appId] = this.emptyState();
        }
        return this.state[appId] || this.emptyState();
    };

    public loaded = (appId: number) => this.stateOf(appId, /*create*/ false).loaded;

    public canLoadMore = (appId: number) => this.stateOf(appId, /*create*/ false).hasMore;

    @action
    public loadMore = async (appId: number) => {
        const state = this.stateOf(appId);
        if (!state.hasMore || state.loading) {
            return Promise.resolve();
        }
        state.loading = true;

        try {
            const pagedResult = await this.fetchMessages(appId, state.nextSince).then(
                (resp) => resp.data
            );
            runInAction(() => {
                const oldest = state.messages[state.messages.length - 1];
                state.messages.push(
                    ...pagedResult.messages.filter(({id}) => !oldest || id < oldest.id)
                );
                state.nextSince = pagedResult.paging.since ?? 0;
                state.hasMore = 'next' in pagedResult.paging;
                state.loaded = true;
            });
        } finally {
            runInAction(() => (state.loading = false));
        }

        return Promise.resolve();
    };

    @action
    public publishSingleMessage = (message: IMessage) => {
        this.stateOf(AllMessages).messages.unshift(message);
        this.stateOf(message.appid).messages.unshift(message);
    };

    @action
    public removeByApp = async (appId: number) => {
        if (appId === AllMessages) {
            await axios.delete(config.get('url') + 'message');
            this.snack('Moved all messages to History');
            this.clearAll();
        } else {
            await axios.delete(config.get('url') + 'application/' + appId + '/message');
            this.snack(`Moved all messages from ${this.appStore.getByID(appId).name} to History`);
            this.clear(AllMessages);
            this.clear(appId);
        }
        for (const {message} of this.pendingDeletes.values()) {
            if (appId === AllMessages || message.appid === appId) {
                this.cancelPendingDelete(message);
            }
        }
        await this.loadMore(appId);
    };

    @action
    public addPendingDelete = (pending: PendingDelete) =>
        this.pendingDeletes.set(pending.message.id, pending);

    @action
    public cancelPendingDelete = (message: IMessage): boolean => {
        const pending = this.pendingDeletes.get(message.id);
        if (pending) {
            this.pendingDeletes.delete(message.id);
            closeSnackbar(pending.key);
        }
        return !!pending;
    };

    @action
    public executePendingDeletes = () =>
        Array.from(this.pendingDeletes.values()).forEach(({message}) => this.removeSingle(message));

    public visible = (message: number): boolean => !this.pendingDeletes.has(message);

    @action
    public removeSingle = async (message: IMessage) => {
        if (!this.pendingDeletes.has(message.id)) {
            return;
        }

        await axios.delete(config.get('url') + 'message/' + message.id, {
            adapter: 'fetch',
            fetchOptions: {keepalive: true},
        });
        this.removeFromList(this.stateOf(AllMessages).messages, message);
        this.removeFromList(this.stateOf(message.appid).messages, message);
        this.cancelPendingDelete(message);
        if (this.state[MessageHistory]) {
            await this.refreshHistory();
        }
    };

    @action
    public clearHistory = () => {
        delete this.state[MessageHistory];
    };

    public refreshHistory = () => {
        this.clearHistory();
        return this.loadMore(MessageHistory);
    };

    public changeHistory = async (message: IMessage, operation: 'restore' | 'purge') => {
        const url = config.get('url') + 'message/history/' + message.id;
        try {
            if (operation === 'restore') {
                await axios.post(url + '/restore');
                this.clear(AllMessages);
                this.clear(message.appid);
                this.snack('Message restored');
            } else {
                await axios.delete(url);
                this.snack('Message permanently deleted');
            }
            this.removeFromList(this.stateOf(MessageHistory, false).messages, message);
        } catch (error) {
            // Other request failures are reported by the shared Axios interceptor.
            if (axios.isAxiosError(error) && error.response?.status === 404) {
                this.snack('This message is no longer in History.');
                if (this.state[MessageHistory]) {
                    await this.refreshHistory();
                }
            }
        }
    };

    public sendMessage = async (
        appId: number,
        message: string,
        title: string,
        priority: number
    ): Promise<void> => {
        const app = this.appStore.getByID(appId);
        const payload: Pick<IMessage, 'appid' | 'title' | 'message' | 'priority'> = {
            appid: appId,
            message,
            priority,
            title,
        };

        await axios.post(`${config.get('url')}message`, payload);
        this.snack(`Message sent to ${app.name}`);
    };

    @action
    public clearAll = () => {
        this.state = {};
        this.createEmptyStatesForApps(this.appStore.getItems());
    };

    @action
    public refreshByApp = async (appId: number) => {
        this.clearAll();
        this.loadMore(appId);
    };

    @action
    private removeFromList(messages: IMessage[], messageToDelete: IMessage): false | number {
        if (messages) {
            const index = messages.findIndex((message) => message.id === messageToDelete.id);
            if (index !== -1) {
                messages.splice(index, 1);
                return index;
            }
        }
        return false;
    }

    @action
    private clear = (appId: number) => (this.state[appId] = this.emptyState());

    private fetchMessages = (
        appId: number,
        since: number
    ): Promise<AxiosResponse<IPagedMessages>> => {
        if (appId === MessageHistory) {
            return axios.get(config.get('url') + 'message/history?since=' + since);
        }
        if (appId === AllMessages) {
            return axios.get(config.get('url') + 'message?since=' + since);
        } else {
            return axios.get(
                config.get('url') + 'application/' + appId + '/message?since=' + since
            );
        }
    };

    private getUnCached = (appId: number): Array<IMessage> => {
        const appToImage: Partial<Record<string, string>> = this.appStore
            .getItems()
            .reduce((all, app) => ({...all, [app.id]: app.image}), {});

        return this.stateOf(appId, false)
            .messages.filter((message) => !this.pendingDeletes.has(message.id))
            .map((message: IMessage): IMessage => ({...message, image: appToImage[message.appid]}));
    };

    private cache = new Map<number, IComputedValue<Array<IMessage>>>();

    public get = (appId: number): Array<IMessage> => {
        let cached = this.cache.get(appId);
        if (!cached) {
            cached = computed(() => this.getUnCached(appId));
            this.cache.set(appId, cached);
        }
        return cached.get();
    };

    private clearCache = () => this.cache.clear();

    private createEmptyStatesForApps = (apps: IApplication[]) => {
        apps.map((app) => app.id).forEach((id) => this.stateOf(id, /*create*/ true));
        this.clearCache();
    };

    private emptyState = (): MessagesState => ({
        messages: observable.array(),
        hasMore: true,
        nextSince: 0,
        loaded: false,
        loading: false,
    });
}
