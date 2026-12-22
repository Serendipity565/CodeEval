import java.util.*;
 
public class Main{
    public static void main(String[] args){
        Scanner sc = new Scanner(System.in);
        int t = sc.nextInt();
        while(t-- > 0){
            int n = sc.nextInt();
            int m = sc.nextInt();
            List<Integer> eyeSight = new ArrayList<>();
            for(int i = 0 ; i < n*m; ++i)
                eyeSight.add(sc.nextInt());
            Collections.sort(eyeSight);
            int ans = 0;
            int last = 0;
            for(int i = 0; i < n; ++i){
                if(i > 0){
                    if(eyeSight.get(i - 1) == eyeSight.get(i)){
                        ans += last;
                        continue;
                    }
                }
                ans += i;
                last = i;
            }
            System.out.println(ans);
        }
    }
}
